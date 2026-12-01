-- Several named LLM agents per account, each bound to one role (quest=365).
-- The single user_llm row becomes the agent of the "actions" role (the command
-- field and Telegram). user_llm itself stays: a rolled-back binary still reads
-- the key as it was at migration time. Later edits live only in user_llm_agent.
CREATE TABLE user_llm_agent (
    id BIGSERIAL PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES appuser (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    provider TEXT NOT NULL,
    base_url TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    api_key_enc TEXT NOT NULL DEFAULT '',
    key_hint TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL DEFAULT (now() AT TIME ZONE 'utc'),
    UNIQUE (user_id, name)
);

CREATE TABLE user_llm_binding (
    user_id INTEGER NOT NULL REFERENCES appuser (id) ON DELETE CASCADE,
    role TEXT NOT NULL,
    agent_id BIGINT NOT NULL REFERENCES user_llm_agent (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, role)
);

INSERT INTO user_llm_agent (user_id, name, provider, base_url, model, api_key_enc, key_hint, updated_at)
SELECT user_id,
    CASE provider
        WHEN 'groq' THEN 'Groq'
        WHEN 'openai' THEN 'OpenAI'
        WHEN 'openrouter' THEN 'OpenRouter'
        ELSE 'Свой'
    END,
    provider, base_url, model, api_key_enc, key_hint, updated_at
FROM user_llm;

INSERT INTO user_llm_binding (user_id, role, agent_id)
SELECT user_id, 'actions', id FROM user_llm_agent;

GRANT SELECT, INSERT, UPDATE, DELETE ON user_llm_agent, user_llm_binding TO quests_app;
GRANT USAGE, SELECT ON SEQUENCE user_llm_agent_id_seq TO quests_app;
