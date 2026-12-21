-- Additive upgrade. The old users.role and dept values remain the compatibility
-- clearance and the immutable business key respectively. Never rewrite historical data.
SET LOCAL lock_timeout = '5s';
CREATE TABLE org_departments(
 id bigserial PRIMARY KEY, parent_id bigint REFERENCES org_departments(id) ON DELETE RESTRICT,
 dept_key varchar(48) UNIQUE NOT NULL CHECK(dept_key<>'' AND dept_key<>'*'),
 name varchar(64) NOT NULL, sort integer NOT NULL DEFAULT 0, active boolean NOT NULL DEFAULT true,
 revision bigint NOT NULL DEFAULT 1, CHECK(id IS DISTINCT FROM parent_id)
);
CREATE INDEX org_parent ON org_departments(parent_id);
INSERT INTO org_departments(dept_key,name)
 SELECT DISTINCT dept,dept FROM users ORDER BY dept;
CREATE TABLE org_positions(
 id bigserial PRIMARY KEY, code varchar(48) UNIQUE NOT NULL, name varchar(64) UNIQUE NOT NULL,
 sort integer NOT NULL DEFAULT 0, active boolean NOT NULL DEFAULT true, revision bigint NOT NULL DEFAULT 1
);
CREATE TABLE access_roles(
 id bigserial PRIMARY KEY, code varchar(48) NOT NULL UNIQUE, name varchar(64) NOT NULL UNIQUE,
 note varchar(240) NOT NULL DEFAULT '', builtin boolean NOT NULL DEFAULT false,
 active boolean NOT NULL DEFAULT true, revision bigint NOT NULL DEFAULT 1,
 policy jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(policy)='object'),
 CHECK(NOT builtin OR (active AND code IN ('admin','manager','member')))
);
INSERT INTO access_roles(code,name,note,builtin) VALUES
 ('admin','平台管理员','系统管理、各部门数据及全部业务操作',true),
 ('manager','部门主管','本部门数据、导出、部门报表与知识维护',true),
 ('member','普通成员','本部门授权数据、个人报表与日常协作',true);
CREATE TABLE access_members(
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 role_id bigint NOT NULL REFERENCES access_roles(id) ON DELETE RESTRICT,
 PRIMARY KEY (user_id,role_id)
);
CREATE INDEX access_member_role ON access_members(role_id,user_id);
INSERT INTO access_members(user_id,role_id) SELECT u.id,r.id FROM users u JOIN access_roles r ON r.code=u.role;
CREATE TABLE org_assignments(
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 position_id bigint NOT NULL REFERENCES org_positions(id) ON DELETE RESTRICT,
 PRIMARY KEY(user_id,position_id)
);
CREATE INDEX org_assignment_position ON org_assignments(position_id,user_id);
CREATE TABLE access_subjects(
 user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 limits jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(limits)='object'),
 archived_at timestamptz
);
-- Bootstrap and demo users are created after migrations. Their initial grants are
-- replaced transactionally for accounts created using the new multi-role API.
CREATE FUNCTION initialize_access() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO org_departments(dept_key,name) VALUES(NEW.dept,NEW.dept) ON CONFLICT(dept_key) DO NOTHING;
 INSERT INTO access_members(user_id,role_id) SELECT NEW.id,id FROM access_roles WHERE code=NEW.role AND builtin;
 RETURN NEW;
END $$;
CREATE TRIGGER users_initial_access AFTER INSERT ON users FOR EACH ROW EXECUTE FUNCTION initialize_access();
CREATE TABLE access_menus(
 id bigserial PRIMARY KEY, page varchar(60) UNIQUE,
 parent_id bigint REFERENCES access_menus(id) ON DELETE RESTRICT,
 name varchar(64) NOT NULL, icon varchar(48) NOT NULL DEFAULT '',
 sort integer NOT NULL DEFAULT 0, visible boolean NOT NULL DEFAULT true, revision bigint NOT NULL DEFAULT 1,
 CHECK ((page IS NULL)=(parent_id IS NULL)), CHECK (parent_id IS DISTINCT FROM id)
);
CREATE INDEX menu_order ON access_menus(parent_id,sort,id);
INSERT INTO access_menus(name,sort) VALUES ('工作空间',10),('数据管理',20),('系统管理',30);
INSERT INTO access_menus(page,parent_id,name,sort)
SELECT v.page,g.id,v.title,v.sort FROM (VALUES
 ('overview',10,'经营概览',10),('ask',10,'智能问数',20),('explore',10,'数据探索',30),
 ('cards',10,'我的看板',40),('reports',10,'自动报表',50),('tasks',10,'协作任务',60),('knowledge',10,'知识库',70),
 ('sources',20,'数据源',10),('metrics',20,'指标模型',20),
 ('people',30,'用户管理',10),('roles',30,'角色管理',20),('menus',30,'菜单管理',30),
 ('departments',30,'部门管理',40),('positions',30,'岗位管理',50),('policies',30,'数据权限',60),
 ('sessions',30,'在线会话',70),('logins',30,'登录日志',80),('audit',30,'审计日志',90),
 ('operations',30,'运行状态',100),('settings',30,'系统配置',110)
) AS v(page,group_sort,title,sort) JOIN access_menus g ON g.sort=v.group_sort AND g.page IS NULL;
CREATE INDEX events_action_id ON events(action,id DESC);
CREATE INDEX session_user_expires ON sessions(user_id,expires_at);

