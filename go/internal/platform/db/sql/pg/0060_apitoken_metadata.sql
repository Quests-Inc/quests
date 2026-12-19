-- API token metadata: TTL (expires_at), device binding (device_id for rotation/upsert),
-- client kind ('android', 'mcp', 'overlay', 'git', 'cli', 'bot', 'other'), and description.
ALTER TABLE apitoken ADD COLUMN expires_at TEXT;
ALTER TABLE apitoken ADD COLUMN device_id TEXT;
ALTER TABLE apitoken ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE apitoken ADD COLUMN description TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_apitoken_active_device
    ON apitoken (user_id, device_id)
    WHERE device_id IS NOT NULL AND revoked_at IS NULL;
