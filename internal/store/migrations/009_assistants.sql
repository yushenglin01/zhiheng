-- Model and skill registries contain aliases, never service URLs or secrets.
SET LOCAL lock_timeout = '5s';
CREATE TABLE ai_models (
  id bigserial PRIMARY KEY, code varchar(48) NOT NULL UNIQUE, name varchar(48) NOT NULL UNIQUE,
  note varchar(240) NOT NULL DEFAULT '', provider varchar(48) NOT NULL,
  active boolean NOT NULL DEFAULT true, builtin boolean NOT NULL DEFAULT false,
  revision bigint NOT NULL DEFAULT 1
);
CREATE TABLE ai_skills (
  id bigserial PRIMARY KEY, code varchar(48) NOT NULL UNIQUE, name varchar(48) NOT NULL UNIQUE,
  note varchar(240) NOT NULL DEFAULT '', kind varchar(24) NOT NULL CHECK(kind IN ('data','knowledge','chat','tool')),
  template text NOT NULL, active boolean NOT NULL DEFAULT true, builtin boolean NOT NULL DEFAULT false,
  revision bigint NOT NULL DEFAULT 1
);
CREATE TABLE ai_agents (
  id bigserial PRIMARY KEY, code varchar(48) NOT NULL UNIQUE, name varchar(48) NOT NULL UNIQUE,
  note varchar(240) NOT NULL DEFAULT '', active boolean NOT NULL DEFAULT true, builtin boolean NOT NULL DEFAULT false,
  revision bigint NOT NULL DEFAULT 1, requires_review boolean NOT NULL DEFAULT false,
  model_id bigint NOT NULL REFERENCES ai_models(id) ON DELETE RESTRICT,
  skill_id bigint NOT NULL REFERENCES ai_skills(id) ON DELETE RESTRICT,
  source_id bigint REFERENCES sources(id) ON DELETE RESTRICT,
  greeting varchar(240) NOT NULL DEFAULT '', instruction text NOT NULL DEFAULT ''
);
CREATE INDEX ai_model_agents ON ai_agents(model_id);
CREATE INDEX ai_skill_agents ON ai_agents(skill_id);
CREATE TABLE ai_runs (
  id bigserial PRIMARY KEY, public_key varchar(64) NOT NULL,
  user_id bigint NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  user_revision bigint NOT NULL,
  agent_id bigint NOT NULL REFERENCES ai_agents(id) ON DELETE RESTRICT,
  agent_revision bigint NOT NULL, model_revision bigint NOT NULL, skill_revision bigint NOT NULL,
  kind varchar(24) NOT NULL, agent_name varchar(48) NOT NULL, model_name varchar(48) NOT NULL, skill_name varchar(48) NOT NULL,
  source_id bigint REFERENCES sources(id) ON DELETE RESTRICT,
  release_id bigint REFERENCES releases(id) ON DELETE RESTRICT,
  previous_id bigint REFERENCES ai_runs(id) ON DELETE RESTRICT,
  state varchar(24) NOT NULL CHECK(state IN ('pending','queued','running','succeeded','failed','denied','cancelled','rejected','expired')),
  review_by bigint REFERENCES users(id) ON DELETE RESTRICT,
  reviewed_at timestamptz, reason varchar(240) NOT NULL DEFAULT '',
  question text NOT NULL, output text NOT NULL DEFAULT '',
  detail varchar(300) NOT NULL DEFAULT '', request_id varchar(80) NOT NULL,
  started_at timestamptz, ended_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(user_id,public_key)
);
CREATE INDEX ai_user_runs ON ai_runs(user_id, user_revision, id DESC);
CREATE INDEX ai_agent_runs ON ai_runs(agent_id,id DESC);
CREATE INDEX ai_waiting ON ai_runs(state,id) WHERE state IN ('queued','pending','running');

INSERT INTO ai_models(code,name,note,provider,builtin) VALUES
 ('local','本地规则引擎','离线问数和知识摘录，无需模型服务','local',true);
INSERT INTO ai_skills(code,name,note,kind,template,builtin) VALUES
 ('metrics','指标问数','将自然语言转换为受控指标查询','data','{{question}}',true),
 ('lookup','知识检索','从有权阅读的文档中提取原文和引用','knowledge','{{question}}',true),
 ('writer','文本助手','使用已批准的内网对话模型生成文本','chat','{{question}}',true);
INSERT INTO ai_agents(code,name,note,greeting,skill_id,model_id,builtin)
 SELECT v.code,v.title,v.note,v.greeting,s.id,m.id,true FROM (VALUES
 ('analyst','经营分析师','按授权范围查询经营指标，支持连续追问和维度分析。','选择一个数据源，告诉我想查看的指标和时间。','metrics'),
 ('librarian','知识助理','检索内部知识，回答时标注参考原文和文档来源。','输入业务术语、流程名称或指标口径。','lookup')
 ) AS v(code,title,note,greeting,skill) JOIN ai_skills s ON s.code=v.skill CROSS JOIN ai_models m WHERE m.code='local';
WITH folder AS (INSERT INTO access_menus(name,sort) VALUES ('智能中心',15) RETURNING id)
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT v.page,folder.id,v.title,v.sort FROM folder CROSS JOIN (VALUES
 ('agents','数字员工',10),('runs','运行记录',20),('reviews','审批中心',30),
 ('skills','技能管理',40),('models','模型管理',50)
 ) AS v(page,title,sort);

