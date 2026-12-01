-- A loopback server with sign-in off has no account on the request. Its agents
-- belong to the instance (user_id NULL) rather than to one of the accounts.
ALTER TABLE user_llm_agent ALTER COLUMN user_id DROP NOT NULL;
ALTER TABLE user_llm_agent DROP CONSTRAINT user_llm_agent_user_id_name_key;
CREATE UNIQUE INDEX user_llm_agent_user_name ON user_llm_agent (user_id, name) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX user_llm_agent_instance_name ON user_llm_agent (name) WHERE user_id IS NULL;

ALTER TABLE user_llm_binding DROP CONSTRAINT user_llm_binding_pkey;
ALTER TABLE user_llm_binding ALTER COLUMN user_id DROP NOT NULL;
CREATE UNIQUE INDEX user_llm_binding_user_role ON user_llm_binding (user_id, role) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX user_llm_binding_instance_role ON user_llm_binding (role) WHERE user_id IS NULL;
