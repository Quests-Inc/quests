package schedule

import (
	"context"
	"time"

	"github.com/quests-inc/quests/go/internal/journal"
	"github.com/quests-inc/quests/go/internal/platform/events"
	"github.com/quests-inc/quests/go/internal/platform/timeutil"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
	"github.com/quests-inc/quests/go/internal/store"
)

// How far after UpdatedAt a window_start may land and still count as
// "deadline was set with the window already open" (site/APK postpone:
// deadline=now+N, duration=N → window_start≈updated_at). Covers scheduler
// tick lag of a couple seconds without swallowing a natural crossing that
// happened hours after the deadline was written.
const windowStartSynthSkew = 3 * time.Second

// deadlineSetWithOpenWindow reports whether the urgent window was already
// open (within skew) at the quest's last update — typical of postponeQuest.
// Natural case: deadline written earlier, clock later crosses window_start
// → window_start is well after UpdatedAt → false → fire quest_started.
func deadlineSetWithOpenWindow(q journal.Quest) bool {
	if q.DeadlineAt == nil || q.DurationSeconds == nil || *q.DurationSeconds <= 0 {
		return false
	}
	start := timeutil.WindowStart(*q.DeadlineAt, *q.DurationSeconds)
	return !start.After(timeutil.EnsureUTC(q.UpdatedAt).Add(windowStartSynthSkew))
}

// ExpireOverdue marks active quests past deadline as expired or failed and publishes events.
func ExpireOverdue(ctx context.Context, st *store.Store, hub *events.Hub) ([]int64, error) {
	now := timeutil.NowUTC()
	due, err := st.Journal.ActiveQuestsPastDeadline(ctx, now)
	if err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return nil, nil
	}

	expired := make([]int64, 0, len(due))
	for _, item := range due {
		q, err := st.Journal.GetQuest(ctx, item.ID)
		if err != nil {
			continue
		}
		if q.Status != journal.StatusActive {
			continue
		}
		nextStatus := journal.StatusExpired
		evKind := "quest_expired"
		detail := "просрочено"
		if item.Action == journal.DeadlineFail {
			nextStatus = journal.StatusFailed
			evKind = "quest_failed"
			detail = "провалено после срока"
		}
		q.Status = nextStatus
		q.UpdatedAt = now
		updated, err := st.Journal.UpdateQuest(ctx, q, evKind, detail)
		if err != nil {
			return expired, err
		}
		qid := updated.ID
		hub.Publish(evKind, events.PublishOpts{
			Workspace:    wsctx.From(ctx),
			QuestID:      &qid,
			Title:        updated.Title,
			Description:  updated.Description,
			Detail:       detail,
			Toast:        true,
			Source:       "system",
			Significance: string(updated.Significance),
			Automated:    updated.Automated,
		})
		expired = append(expired, qid)
	}
	return expired, nil
}

// WindowNotifier fires quest_started once when the urgent window opens. It
// remembers what it has already announced per workspace: the maintenance pass
// visits every workspace in turn, and one shared set would be wiped by the next
// workspace's pass, re-announcing everything on the following tick.
type WindowNotifier struct {
	spaces map[int64]*windowSpace
}

type windowSpace struct {
	notified map[int64]struct{}
	seeded   bool
}

func NewWindowNotifier() *WindowNotifier {
	return &WindowNotifier{spaces: map[int64]*windowSpace{}}
}

func (w *WindowNotifier) Notify(ctx context.Context, st *store.Store, hub *events.Hub) ([]int64, error) {
	quests, err := st.Journal.ListQuests(ctx, journal.ListFilter{})
	if err != nil {
		return nil, err
	}
	ws := wsctx.From(ctx)
	sp := w.spaces[ws]
	if sp == nil {
		sp = &windowSpace{notified: map[int64]struct{}{}}
		w.spaces[ws] = sp
	}
	now := timeutil.NowUTC()
	inWindow := make([]journal.Quest, 0)
	live := map[int64]struct{}{}
	for _, q := range quests {
		if q.Status != journal.StatusActive || q.DeadlineAt == nil || q.DurationSeconds == nil {
			continue
		}
		rem := timeutil.RemainingSeconds(q.DeadlineAt, now)
		if rem != nil && *rem <= 0 {
			continue
		}
		if timeutil.IsInUrgentWindow(q.DeadlineAt, q.DurationSeconds, now) {
			inWindow = append(inWindow, q)
			live[q.ID] = struct{}{}
		}
	}
	for id := range sp.notified {
		if _, ok := live[id]; !ok {
			delete(sp.notified, id)
		}
	}
	if !sp.seeded {
		for id := range live {
			sp.notified[id] = struct{}{}
		}
		sp.seeded = true
		return nil, nil
	}
	fired := make([]int64, 0)
	for _, q := range inWindow {
		if _, ok := sp.notified[q.ID]; ok {
			continue
		}
		// Always remember we've seen this window occupancy so a postponed
		// quest does not fire on a later tick while still inside the window.
		sp.notified[q.ID] = struct{}{}
		if deadlineSetWithOpenWindow(q) {
			continue
		}
		qid := q.ID
		hub.Publish("quest_started", events.PublishOpts{
			Workspace:    wsctx.From(ctx),
			QuestID:      &qid,
			Title:        q.Title,
			Description:  q.Description,
			Detail:       "началось задание",
			Toast:        true,
			Source:       "system",
			Significance: string(q.Significance),
			Automated:    q.Automated,
		})
		fired = append(fired, qid)
	}
	return fired, nil
}
