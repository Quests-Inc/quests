-- Short-lived quota reservations for in-flight attachment uploads so concurrent
-- requests across processes cannot all pass the workspace quota check at once.
CREATE TABLE attachment_quota_reservation (
    id           TEXT PRIMARY KEY,
    workspace_id INTEGER NOT NULL DEFAULT app_workspace() REFERENCES workspace(id) ON DELETE CASCADE,
    size_bytes   BIGINT NOT NULL CHECK (size_bytes >= 0),
    expires_at   TIMESTAMPTZ NOT NULL
);

CREATE INDEX ix_attachment_quota_reservation_ws_exp
    ON attachment_quota_reservation (workspace_id, expires_at);

ALTER TABLE attachment_quota_reservation ENABLE ROW LEVEL SECURITY;
CREATE POLICY workspace_isolation ON attachment_quota_reservation
    USING (workspace_id = (SELECT app_workspace()))
    WITH CHECK (workspace_id = (SELECT app_workspace()));
