-- Server-side lazy cache of the latest commit and sync state per repository.
ALTER TABLE repository
    ADD COLUMN IF NOT EXISTS last_commit_sha    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_commit_title  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_commit_author TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_commit_at     TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS active_branch      TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS branches_count     INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_synced_at     TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_sync_error    TEXT NOT NULL DEFAULT '';
