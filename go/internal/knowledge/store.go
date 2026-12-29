// Package knowledge is the notes-and-files context (ADR-0001): notes with their tree, reading statistics and
// freshness checks, attachments with their versions, and search over notes.
package knowledge

import (
	"context"
	"database/sql"

	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/kernel"
	"github.com/quests-inc/quests/go/internal/platform/apperr"
	"github.com/quests-inc/quests/go/internal/platform/dbx"
	"github.com/quests-inc/quests/go/internal/platform/secretbox"
)

// Store is the context's data access: the PostgreSQL database behind the row-level-security driver.
type Store struct {
	DB      *sql.DB
	Keyring *secretbox.WorkspaceKeyring
}

// Errors and helpers shared with the other contexts (platform/apperr, platform/dbx, kernel).
var (
	ErrNotFound       = apperr.ErrNotFound
	ErrConflict       = apperr.ErrConflict
	ErrBadRunnerLabel = kernel.ErrBadRunnerLabel
	ErrBadRunOn       = kernel.ErrBadRunOn
	NormalizeRunOn    = kernel.NormalizeRunOn
	ValidRunOn        = kernel.ValidRunOn
	SafeIconName      = kernel.SafeIconName

	errBad        = apperr.Bad
	boolInt       = dbx.BoolInt
	nullStr       = dbx.NullStr
	parseNullTime = dbx.ParseNullTime
	trimTo        = dbx.TrimTo
)

type rowScanner = dbx.Scanner

// guardCommandUpdate applies the shared policy for user code (kernel.Commands): owner-only authoring, runner required, and owner-only run_on changes.
func (s *Store) guardCommandUpdate(ctx context.Context, command, old, runOn, oldRunOn *string) error {
	return kernel.Commands{Roles: &identity.Store{DB: s.DB}}.CheckUpdate(ctx, command, old, runOn, oldRunOn)
}
