SET LOCAL lock_timeout='5s';
CREATE TABLE ai_employee_files(
 id bigserial PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users(id), agent_id bigint NOT NULL REFERENCES ai_agents(id),
 path varchar(240) NOT NULL, body text NOT NULL, revision bigint NOT NULL CHECK(revision>0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(octet_length(body)<=262144), UNIQUE(owner_id,agent_id,path)
);
