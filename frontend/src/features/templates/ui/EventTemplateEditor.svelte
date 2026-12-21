<script lang="ts">
  import { untrack } from 'svelte'
  import {
    createEventTemplate,
    deleteEventTemplate,
    listEventTemplateEvents,
    updateEventTemplate,
  } from '@/shared/api/events.ts'
  import type { EventRead, EventTemplateRead } from '@/shared/api/journal.gen'
  import { PeriodPicker } from '@/entities/template'
  import { ColorIconPicker } from '@/entities/questline'
  import ConfirmModal from '@/shared/ui/ConfirmModal.svelte'
  import DurationInput from '@/shared/ui/DurationInput.svelte'
  import Icon from '@/shared/ui/Icon.svelte'
  import TimeSelect from '@/shared/ui/TimeSelect.svelte'

  import { EVENT_COLOR, EVENT_ICONS } from '@/shared/lib/event.ts'
  import { buildRecurrence, parseRecurrence, type RecurrenceFreq } from '@/shared/lib/recurrence.ts'
  import { parseApiDate } from '@/shared/lib/time.ts'
  import { toast } from '@/shared/lib/toasts.svelte.ts'

  let {
    template = null,
    onSaved,
    onDeleted,
    onOpenEvent,
  }: {
    template: EventTemplateRead | null
    onSaved: (saved: EventTemplateRead) => void
    onDeleted: () => void
    onOpenEvent?: (id: number) => void
  } = $props()

  let title = $state('')
  let description = $state('')
  let color = $state(EVENT_COLOR)
  let icon = $state('calendar')
  let allDay = $state(true)
  let startHour = $state('12')
  let startMinute = $state('00')
  let durHours = $state('0')
  let durMinutes = $state('30')
  let enabled = $state(true)
  let freq = $state('weekly')
  let weekdays = $state(new Set<number>([0]))
  let monthdays = $state(new Set<number>([1]))
  let cycleLength = $state(4)
  let cycleDays = $state(new Set<number>([1, 2]))
  let recStart = $state('')
  let recUntil = $state('')
  let recRaw = $state('')
  let saving = $state(false)
  let deleting = $state(false)
  let deleteOpen = $state(false)
  let error = $state('')
  let recentEvents = $state<EventRead[]>([])

  function todayStr() {
    const d = new Date()
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  }

  $effect(() => {
    const tpl = template
    untrack(() => {
      error = ''
      if (tpl) {
        title = tpl.title
        description = tpl.description || ''
        color = tpl.color || EVENT_COLOR
        icon = tpl.icon || 'calendar'
        allDay = Boolean(tpl.all_day)
        const [h = '12', m = '00'] = (tpl.start_time || '12:00').split(':')
        startHour = h.padStart(2, '0')
        startMinute = m.padStart(2, '0')
        const secs = tpl.duration_seconds || 0
        durHours = String(Math.floor(secs / 3600))
        durMinutes = String(Math.floor((secs % 3600) / 60))
        enabled = Boolean(tpl.enabled)
        recStart = tpl.recurrence_start || todayStr()
        const pr = parseRecurrence(tpl.recurrence)
        freq = pr.custom ? 'weekly' : pr.freq === 'none' ? 'weekly' : pr.freq
        weekdays = new Set(pr.weekdays.length ? pr.weekdays : [0])
        monthdays = new Set(pr.monthdays.length ? pr.monthdays : [1])
        cycleLength = pr.freq === 'cycle' ? pr.interval : 4
        cycleDays = new Set(pr.cycleDays.length ? pr.cycleDays : [1, 2])
        recUntil = pr.until
        recRaw = pr.custom ? pr.raw : ''
        void listEventTemplateEvents(tpl.id)
          .then((rows) => {
            recentEvents = Array.isArray(rows) ? rows : []
          })
          .catch(() => {
            recentEvents = []
          })
      } else {
        title = ''
        description = ''
        color = EVENT_COLOR
        icon = 'calendar'
        allDay = true
        startHour = '12'
        startMinute = '00'
        durHours = ''
        durMinutes = '30'
        enabled = true
        freq = 'weekly'
        weekdays = new Set([0])
        monthdays = new Set([1])
        cycleLength = 4
        cycleDays = new Set([1, 2])
        recStart = todayStr()
        recUntil = ''
        recRaw = ''
        recentEvents = []
      }
    })
  })

  async function save(e: SubmitEvent) {
    e.preventDefault()
    if (!title.trim()) {
      error = 'Нужно название'
      return
    }
    const durationSeconds = (Number(durHours) || 0) * 3600 + (Number(durMinutes) || 0) * 60
    const recurrence =
      recRaw ||
      buildRecurrence({
        freq: freq as RecurrenceFreq,
        interval: freq === 'cycle' ? cycleLength : 1,
        weekdays: [...weekdays],
        monthdays: [...monthdays],
        cycleDays: [...cycleDays],
        until: recUntil,
      })
    const payload = {
      title: title.trim(),
      description: description.trim(),
      all_day: allDay,
      start_time: `${startHour}:${startMinute}`,
      duration_seconds: durationSeconds,
      color,
      icon,
      recurrence,
      recurrence_start: recStart || todayStr(),
      enabled,
    }
    saving = true
    error = ''
    try {
      const saved = template?.id
        ? await updateEventTemplate(template.id, payload)
        : await createEventTemplate(payload)
      toast(template?.id ? 'Шаблон события сохранён' : 'Шаблон события создан', { kind: 'success', ttl: 1600 })
      onSaved(saved)
    } catch (err) {
      error = err instanceof Error ? err.message : 'Не сохранилось'
    } finally {
      saving = false
    }
  }

  async function confirmDelete() {
    if (!template?.id) return
    deleting = true
    try {
      await deleteEventTemplate(template.id)
      deleteOpen = false
      toast('Шаблон события удалён', { kind: 'success', ttl: 1600 })
      onDeleted()
    } catch (err) {
      error = err instanceof Error ? err.message : 'Не удалилось'
      deleteOpen = false
    } finally {
      deleting = false
    }
  }

  function formatEvDate(iso: string) {
    const d = parseApiDate(iso)
    return d ? d.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short', year: 'numeric' }) : iso
  }
</script>

<form class="et-editor formscope" onsubmit={save}>
  <header class="et-editor__head">
    <h2 id="event-tpl-modal-title">{template?.id ? template.title : 'Новый шаблон события'}</h2>
    <label class="check">
      <input type="checkbox" bind:checked={enabled} />
      Включён
    </label>
  </header>

  {#if error}
    <p class="form-error" role="alert">{error}</p>
  {/if}

  <label class="field">
    <span class="label">Название</span>
    <input type="text" bind:value={title} required />
  </label>

  <label class="field">
    <span class="label">Описание</span>
    <textarea rows="3" bind:value={description}></textarea>
  </label>

  <ColorIconPicker bind:color bind:icon icons={EVENT_ICONS} ownerLabel="этого шаблона события" />

  <div class="field">
    <span class="label">Время</span>
    <div class="et-editor__when">
      <label class="check">
        <input type="checkbox" bind:checked={allDay} />
        Весь день
      </label>
      {#if !allDay}
        <TimeSelect bind:hour={startHour} bind:minute={startMinute} label="Начало" />
        <DurationInput bind:hours={durHours} bind:minutes={durMinutes} label="Длительность" />
      {/if}
    </div>
  </div>

  <div class="field">
    <span class="label">Повтор</span>
    <PeriodPicker bind:freq bind:weekdays bind:monthdays bind:cycleLength bind:cycleStart={recStart} bind:cycleDays />
    <div class="et-editor__row et-editor__row--meta">
      {#if freq !== 'cycle'}
        <label class="field">
          <span class="label">Начало серии</span>
          <input type="date" bind:value={recStart} />
        </label>
      {/if}
      <label class="field">
        <span class="label">До даты</span>
        <input type="date" bind:value={recUntil} />
      </label>
    </div>
    {#if recRaw}
      <code class="et-editor__raw">{recRaw}</code>
    {/if}
  </div>

  <footer class="et-editor__foot">
    {#if template?.id}
      <button type="button" class="btn btn--danger" onclick={() => (deleteOpen = true)} disabled={saving || deleting}>
        Удалить
      </button>
    {/if}
    <span class="et-editor__spacer"></span>
    <button type="submit" class="btn btn--accent" disabled={saving || deleting}>
      <Icon name="save" size={14} />
      {saving ? 'Сохраняем…' : template?.id ? 'Сохранить' : 'Создать'}
    </button>
  </footer>

  {#if template?.id && recentEvents.length > 0}
    <section class="et-editor__recent">
      <h3>Материализованные события ({recentEvents.length})</h3>
      <ul>
        {#each recentEvents as ev (ev.id)}
          <li>
            <button type="button" class="et-editor__evlink" onclick={() => onOpenEvent?.(ev.id)}>
              <span>{ev.title}</span>
              <span class="et-editor__evdate">{formatEvDate(ev.starts_at)}</span>
            </button>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</form>

<ConfirmModal
  open={deleteOpen}
  title="Удалить шаблон события?"
  message={title ? `Удалить серию «${title}»? Уже материализованные события останутся в календаре.` : ''}
  confirmLabel="Удалить"
  busy={deleting}
  onCancel={() => {
    if (!deleting) deleteOpen = false
  }}
  onConfirm={confirmDelete}
/>

<style>
  .et-editor {
    display: grid;
    gap: 0.9rem;
    max-width: 44rem;
    padding: 1.15rem 1.35rem;
  }

  .et-editor__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }

  .et-editor__head h2 {
    margin: 0;
    font-family: var(--font-display, Georgia, serif);
    font-size: 1.25rem;
    color: var(--color-fg, #e8e8e8);
  }

  .et-editor__enabled,
  .et-editor__check {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.85rem;
    color: var(--color-fg, #e8e8e8);
    cursor: pointer;
  }

  .et-editor__when {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
  }

  .et-editor__sub {
    margin-top: 0.45rem;
  }

  .et-editor__row {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.65rem;
    margin-top: 0.45rem;
    align-items: end;
  }

  .et-editor__row--meta {
    grid-template-columns: repeat(auto-fit, minmax(9rem, 1fr));
  }

  .et-editor__raw {
    margin-top: 0.35rem;
    font-size: 0.78rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .et-editor__foot {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding-top: 0.5rem;
    border-top: 1px solid var(--color-border, #333);
  }

  .et-editor__spacer {
    flex: 1;
  }

  .et-editor__recent h3 {
    margin: 0.5rem 0 0.4rem;
    font-size: 0.78rem;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--color-fg-subtle, #888);
  }

  .et-editor__recent ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.25rem;
  }

  .et-editor__evlink {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg-raised, #1a1a1a);
    color: var(--color-fg, #e8e8e8);
    font: inherit;
    font-size: 0.85rem;
    cursor: pointer;
  }

  .et-editor__evlink:hover {
    border-color: var(--color-accent, #c9a227);
  }

  .et-editor__evdate {
    color: var(--color-fg-muted, #9a9a9a);
    font-size: 0.78rem;
  }
</style>
