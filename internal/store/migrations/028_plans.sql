SET LOCAL lock_timeout='5s';
ALTER TABLE ai_boards ADD COLUMN planning jsonb;
ALTER TABLE ai_runs ADD COLUMN plan_role varchar(16) NOT NULL DEFAULT '';
INSERT INTO access_menus(page,parent_id,name,sort)
 SELECT 'plans',parent_id,'自主规划',18 FROM access_menus WHERE page='agents';

