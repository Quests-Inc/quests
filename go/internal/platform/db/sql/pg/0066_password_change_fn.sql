-- Allow the API role (quests_app) to rotate a user's own password hash without
-- granting broad UPDATE(password_hash) privileges on appuser. The caller must
-- prove knowledge of the existing hash.
CREATE OR REPLACE FUNCTION change_user_password(
    p_user_id  BIGINT,
    p_old_hash TEXT,
    p_new_hash TEXT
) RETURNS BOOLEAN
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    IF p_new_hash IS NULL OR p_new_hash = '' THEN
        RETURN FALSE;
    END IF;
    UPDATE appuser
       SET password_hash = p_new_hash
     WHERE id = p_user_id
       AND is_active = 1
       AND password_hash = p_old_hash;
    RETURN FOUND;
END;
$$;

REVOKE ALL ON FUNCTION change_user_password(BIGINT, TEXT, TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION change_user_password(BIGINT, TEXT, TEXT) TO quests_app;
