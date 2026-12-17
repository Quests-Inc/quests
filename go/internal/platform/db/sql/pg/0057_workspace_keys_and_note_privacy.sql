-- Per-workspace envelope encryption keys (sealed by server master key)
-- and private-note search_vec isolation.

CREATE TABLE IF NOT EXISTS workspace_key (
    id SERIAL PRIMARY KEY,
    workspace_id INTEGER NOT NULL UNIQUE REFERENCES workspace(id) ON DELETE CASCADE,
    key_sealed TEXT NOT NULL,
    key_version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    rotated_at TEXT NOT NULL
);

-- Private notes must never have their body or variables indexed in search_vec.
CREATE OR REPLACE FUNCTION note_search_text (p_note_id INTEGER) RETURNS TEXT
LANGUAGE sql STABLE
SET search_path = pg_catalog, public
AS $$
    SELECT left(
        CASE WHEN n.is_private <> 0 THEN n.title
             ELSE n.title || ' ' || n.description || ' ' || coalesce(
                 (SELECT string_agg(nv.name || ' ' || nv.value, ' ')
                  FROM named_value nv WHERE nv.note_id = n.id), '')
        END,
        300000)
    FROM note n WHERE n.id = p_note_id
$$;

DROP TRIGGER IF EXISTS note_search_vec_note ON note;
CREATE TRIGGER note_search_vec_note
AFTER INSERT OR UPDATE OF title, description, is_private ON note
FOR EACH ROW EXECUTE FUNCTION note_search_vec_refresh_note();

UPDATE note SET search_vec = to_tsvector('russian', note_search_text(id))
WHERE is_private <> 0;
