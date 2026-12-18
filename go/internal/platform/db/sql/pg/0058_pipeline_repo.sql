-- Dedicated CI pipeline link on quests (separate from repository_link).

ALTER TABLE quest ADD COLUMN IF NOT EXISTS pipeline_repo_id INTEGER REFERENCES repository(id) ON DELETE SET NULL;
ALTER TABLE quest ADD COLUMN IF NOT EXISTS pipeline_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE quest ADD COLUMN IF NOT EXISTS pipeline_tip TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_quest_pipeline_repo ON quest(pipeline_repo_id) WHERE pipeline_repo_id IS NOT NULL;
