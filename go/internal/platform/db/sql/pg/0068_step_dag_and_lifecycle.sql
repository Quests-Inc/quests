-- ADR-0009: step dependency DAG, explicit step statuses, quest in_progress, and per-quest failure_policy.

ALTER TABLE quest
    ADD COLUMN IF NOT EXISTS failure_policy TEXT NOT NULL DEFAULT 'fail_fast'
    CHECK (failure_policy IN ('fail_fast', 'continue'));

ALTER TABLE questtemplate
    ADD COLUMN IF NOT EXISTS failure_policy TEXT NOT NULL DEFAULT 'fail_fast'
    CHECK (failure_policy IN ('fail_fast', 'continue'));

DROP INDEX IF EXISTS ux_quest_active_dedupe;
CREATE UNIQUE INDEX ux_quest_active_dedupe
    ON quest (workspace_id, dedupe_key)
    WHERE dedupe_key IS NOT NULL
      AND deleted_at IS NULL
      AND status IN ('active', 'in_progress', 'frozen');

ALTER TABLE queststep
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'done', 'failed', 'skipped'));

ALTER TABLE queststep
    ADD COLUMN IF NOT EXISTS fail_reason TEXT NOT NULL DEFAULT '';

UPDATE queststep
SET status = 'done'
WHERE progress_current >= progress_total
  AND status = 'pending';

UPDATE queststep
SET status = 'failed'
WHERE status = 'pending'
  AND run_status = 'fail';

CREATE TABLE IF NOT EXISTS queststep_dep (
    workspace_id INTEGER NOT NULL DEFAULT app_workspace() REFERENCES workspace(id) ON DELETE CASCADE,
    step_id INTEGER NOT NULL REFERENCES queststep(id) ON DELETE CASCADE,
    depends_on_step_id INTEGER NOT NULL REFERENCES queststep(id) ON DELETE CASCADE,
    PRIMARY KEY (step_id, depends_on_step_id),
    CHECK (step_id <> depends_on_step_id)
);

CREATE INDEX IF NOT EXISTS idx_queststep_dep_depends_on ON queststep_dep(depends_on_step_id);

ALTER TABLE queststep_dep ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS workspace_isolation ON queststep_dep;
CREATE POLICY workspace_isolation ON queststep_dep
    USING (workspace_id = (SELECT app_workspace()))
    WITH CHECK (workspace_id = (SELECT app_workspace()));
GRANT SELECT, INSERT, UPDATE, DELETE ON queststep_dep TO quests_app;

INSERT INTO queststep_dep (workspace_id, step_id, depends_on_step_id)
SELECT s.workspace_id, s.id, prev.id
FROM (
    SELECT id, workspace_id, quest_id, wait_previous,
           LAG(id) OVER (PARTITION BY quest_id ORDER BY sort_order, id) AS prev_id
    FROM queststep
    WHERE quest_id IS NOT NULL
) s
JOIN queststep prev ON prev.id = s.prev_id
WHERE s.wait_previous <> 0 AND s.prev_id IS NOT NULL
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS questtemplatestep_dep (
    workspace_id INTEGER NOT NULL DEFAULT app_workspace() REFERENCES workspace(id) ON DELETE CASCADE,
    step_id INTEGER NOT NULL REFERENCES questtemplatestep(id) ON DELETE CASCADE,
    depends_on_step_id INTEGER NOT NULL REFERENCES questtemplatestep(id) ON DELETE CASCADE,
    PRIMARY KEY (step_id, depends_on_step_id),
    CHECK (step_id <> depends_on_step_id)
);

CREATE INDEX IF NOT EXISTS idx_questtemplatestep_dep_depends_on ON questtemplatestep_dep(depends_on_step_id);

ALTER TABLE questtemplatestep_dep ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS workspace_isolation ON questtemplatestep_dep;
CREATE POLICY workspace_isolation ON questtemplatestep_dep
    USING (workspace_id = (SELECT app_workspace()))
    WITH CHECK (workspace_id = (SELECT app_workspace()));
GRANT SELECT, INSERT, UPDATE, DELETE ON questtemplatestep_dep TO quests_app;

INSERT INTO questtemplatestep_dep (workspace_id, step_id, depends_on_step_id)
SELECT s.workspace_id, s.id, prev.id
FROM (
    SELECT id, workspace_id, template_id, wait_previous,
           LAG(id) OVER (PARTITION BY template_id ORDER BY sort_order, id) AS prev_id
    FROM questtemplatestep
    WHERE template_id IS NOT NULL
) s
JOIN questtemplatestep prev ON prev.id = s.prev_id
WHERE s.wait_previous <> 0 AND s.prev_id IS NOT NULL
ON CONFLICT DO NOTHING;
