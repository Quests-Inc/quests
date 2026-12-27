-- Idempotent quest creation: at most one open (active/frozen, non-trashed) quest
-- per (workspace_id, dedupe_key). Closing or trashing the quest frees the key.
ALTER TABLE quest ADD COLUMN dedupe_key TEXT;

CREATE UNIQUE INDEX ux_quest_active_dedupe
    ON quest (workspace_id, dedupe_key)
    WHERE dedupe_key IS NOT NULL
      AND deleted_at IS NULL
      AND status IN ('active', 'frozen');
