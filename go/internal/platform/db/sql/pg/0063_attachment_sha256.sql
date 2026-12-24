-- Store SHA-256 hex digest per attachment revision for duplicate detection and backup verification.
ALTER TABLE attachment_revision
    ADD COLUMN IF NOT EXISTS sha256 TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS ix_attachment_revision_sha256
    ON attachment_revision (attachment_id, sha256)
    WHERE sha256 <> '';
