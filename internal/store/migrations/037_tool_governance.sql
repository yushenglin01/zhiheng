SET LOCAL lock_timeout='5s';
CREATE TABLE ai_tool_policies(
 id bigserial PRIMARY KEY,
 rules jsonb NOT NULL CHECK(jsonb_typeof(rules)='array'),
 author_id bigint NOT NULL REFERENCES users(id),
 author_name text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_tool_previews(
 id bigserial PRIMARY KEY,
 token_hash char(64) NOT NULL UNIQUE,
 user_id bigint NOT NULL REFERENCES users(id),
 user_revision bigint NOT NULL,
 base_id bigint NOT NULL,
 digest char(64) NOT NULL,
 expires_at timestamptz NOT NULL
);
CREATE INDEX ai_tool_preview_expiry ON ai_tool_previews(expires_at);
CREATE TABLE ai_tool_approvals(
 id bigserial PRIMARY KEY,
 original_id bigint NOT NULL UNIQUE REFERENCES ai_runs(id),
 user_id bigint NOT NULL REFERENCES users(id),
 user_revision bigint NOT NULL,
 user_name text NOT NULL,
 agent_id bigint NOT NULL REFERENCES ai_agents(id),
 agent_name text NOT NULL,
 tool_name text NOT NULL,
 scope text NOT NULL CHECK(scope IN ('thread','employee')),
 thread_id bigint,
 reviewer_id bigint NOT NULL REFERENCES users(id),
 reviewer_revision bigint NOT NULL,
 reviewer_name text NOT NULL,
 policy_id bigint NOT NULL DEFAULT 0,
 binding char(64) NOT NULL,
 remaining int NOT NULL CHECK(remaining BETWEEN 0 AND 10),
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 revoked_at timestamptz,
 revoked_by bigint REFERENCES users(id)
);
CREATE INDEX ai_tool_approval_live ON ai_tool_approvals(user_id,agent_id,binding) WHERE revoked_at IS NULL;
ALTER TABLE ai_runs ADD COLUMN reuse_id bigint REFERENCES ai_tool_approvals(id);
