SET LOCAL lock_timeout='5s';
CREATE TABLE ai_service_checks (
 id bigserial PRIMARY KEY,
 kind varchar(12) NOT NULL,
 service varchar(160) NOT NULL,
 state varchar(20) NOT NULL,
 detail varchar(240) NOT NULL,
 cause varchar(20) NOT NULL,
 elapsed_ms bigint NOT NULL DEFAULT 0,
 checked_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_service_checks_latest ON ai_service_checks(kind,service,id DESC);
CREATE INDEX ai_service_checks_recent ON ai_service_checks(checked_at DESC);
