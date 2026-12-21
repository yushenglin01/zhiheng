SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_runs ADD COLUMN tool_arguments text NOT NULL DEFAULT '' CHECK(octet_length(tool_arguments)<=16384);

