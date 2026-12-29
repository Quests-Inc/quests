package kernel

import (
	"context"
	"errors"
	"strings"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/platform/wsctx"
)

// ErrCommandOwner is returned when a member (not an owner) sets a command.
var ErrCommandOwner = errors.New("команды проверок и источников могут задавать только владельцы пространства")

// ErrNoRunner is returned for a command with no runner: commands execute on runners only
// (quests-runner on any device, the server's own host included).
var ErrNoRunner = errors.New("команды запускаются только на раннере — выберите устройство (раннер)")

// RoleLookup says what role a user has in a workspace ("" = none); identity.Store is one.
type RoleLookup interface {
	MemberRole(ctx context.Context, workspaceID, userID int64) (string, error)
}

// commandAuthor refuses a command (or changing the runner it executes on) written by someone who is not an owner of
// the workspace. A command runs with the authority of the machine that executes it (a runner the owner registered), so
// authoring one or retargeting it to another runner is an owner's right.
// old / oldRunOn are the values already stored (nil for a new one): leaving both unchanged is fine, so a member can
// still edit the rest of a step, a template or a note.
func commandAuthor(ctx context.Context, roles RoleLookup, command, old, runOn, oldRunOn *string) error {
	if command == nil || strings.TrimSpace(*command) == "" {
		return nil
	}
	if old != nil && strings.TrimSpace(*old) == strings.TrimSpace(*command) && sameRunOn(oldRunOn, runOn) {
		return nil
	}
	uid := wsctx.UserFrom(ctx)
	if uid == 0 {
		return nil // background work, auth off
	}
	if uid == wsctx.ActorAutomation {
		return ErrCommandOwner
	}
	role, err := roles.MemberRole(ctx, wsctx.From(ctx), uid)
	if err != nil {
		return err
	}
	if role != identity.RoleOwner {
		return ErrCommandOwner
	}
	return nil
}

func sameRunOn(a, b *string) bool {
	na := NormalizeRunOn(a)
	nb := NormalizeRunOn(b)
	sa, sb := "", ""
	if na != nil {
		sa = *na
	}
	if nb != nil {
		sb = *nb
	}
	return sa == sb
}

// commandExec refuses a command that has no runner (non-empty command, run_on empty).
func commandExec(command, runOn *string) error {
	if command == nil || strings.TrimSpace(*command) == "" {
		return nil
	}
	if runOn != nil && strings.TrimSpace(*runOn) != "" {
		return nil
	}
	return ErrNoRunner
}

// Commands is the one policy for user code: every place that stores a command (a step check, a note check, a template
// emit) asks it, instead of keeping its own pair of guards.
type Commands struct {
	Roles RoleLookup
}

// Check refuses a command that its author may not write (not an owner of the workspace) or that has no runner to
// execute on. old is the command already stored (nil for a new one), runOn the runner label it is bound to.
// Callers updating an existing command should use CheckUpdate so run_on changes are also restricted to owners.
func (c Commands) Check(ctx context.Context, command, old, runOn *string) error {
	return c.CheckUpdate(ctx, command, old, runOn, runOn)
}

// CheckUpdate is like Check, also refusing a non-owner who changes run_on on an existing command.
func (c Commands) CheckUpdate(ctx context.Context, command, old, runOn, oldRunOn *string) error {
	if err := commandAuthor(ctx, c.Roles, command, old, runOn, oldRunOn); err != nil {
		return err
	}
	return commandExec(command, runOn)
}

// AuthorScript refuses choosing a script for a check or an emit (or retargeting its runner) to someone who is not an
// owner: a script runs code like a command does, so attaching or retargeting one is the same right.
func (c Commands) AuthorScript(ctx context.Context) error {
	marker := "script"
	return commandAuthor(ctx, c.Roles, &marker, nil, nil, nil)
}
