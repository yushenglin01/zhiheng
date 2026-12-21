-- Null prices mean unpriced. A known zero tariff is an explicit zero.
SET LOCAL lock_timeout = '5s';
ALTER TABLE ai_models ADD COLUMN tune jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(tune)='object'), ADD COLUMN selected varchar(240) NOT NULL DEFAULT '';
CREATE TABLE ai_tariffs (
 service varchar(48) PRIMARY KEY, revision bigint NOT NULL DEFAULT 1, enabled boolean NOT NULL DEFAULT true,
 input_rate bigint NOT NULL CHECK(input_rate BETWEEN 0 AND 100000000), output_rate bigint NOT NULL CHECK(output_rate BETWEEN 0 AND 100000000),
 updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE ai_usage ADD COLUMN model varchar(240) NOT NULL DEFAULT '', ADD COLUMN protocol varchar(24) NOT NULL DEFAULT '',
 ADD COLUMN input_rate bigint, ADD COLUMN output_rate bigint;
CREATE INDEX ai_attempts_live ON ai_usage(service) WHERE state='running';
CREATE INDEX ai_metered_since ON ai_usage(created_at);
CREATE TABLE ai_run_events (
 id bigserial PRIMARY KEY, run_id bigint NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
 state varchar(24) NOT NULL, phase varchar(64) NOT NULL DEFAULT '', service_alias varchar(48) NOT NULL DEFAULT '',
 event varchar(20) NOT NULL, at_time timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ai_run_events_by_run ON ai_run_events(run_id,id);
CREATE FUNCTION track_run_state() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE op text;
BEGIN
 IF TG_OP='INSERT' THEN op:='created';
 ELSIF NEW.state IS DISTINCT FROM OLD.state THEN op:='state';
 ELSIF NEW.service_alias IS DISTINCT FROM OLD.service_alias THEN op:='service';
 ELSIF NEW.phase IS DISTINCT FROM OLD.phase THEN op:='phase';
 ELSE RETURN NEW; END IF;
 INSERT INTO ai_run_events(run_id,state,phase,service_alias,event)
 VALUES(NEW.id,NEW.state,NEW.phase,NEW.service_alias,op);
 RETURN NEW;
END $$;
CREATE TRIGGER ai_run_events_update AFTER INSERT OR UPDATE OF state,phase,service_alias ON ai_runs FOR EACH ROW EXECUTE FUNCTION track_run_state();
