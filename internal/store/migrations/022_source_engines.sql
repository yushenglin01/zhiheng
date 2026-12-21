SET LOCAL lock_timeout = '5s';
ALTER TABLE sources ADD CONSTRAINT sources_engine_allowed CHECK(kind IN ('csv','postgres','mysql','mariadb','clickhouse')) NOT VALID;
ALTER TABLE sources VALIDATE CONSTRAINT sources_engine_allowed;
ALTER TABLE sources DROP CONSTRAINT sources_kind_check;

