SET LOCAL lock_timeout = '5s';

-- Existing sources are unconfigured. A reused snapshot's creation time is
-- not the time the source was last successfully read.
ALTER TABLE sources
  ADD COLUMN last_read_at timestamptz,
  ADD COLUMN warn_hours integer NOT NULL DEFAULT 0,
  ADD COLUMN stop_hours integer NOT NULL DEFAULT 0,
  ADD CONSTRAINT sources_freshness_hours CHECK (
    warn_hours BETWEEN 0 AND 8760 AND stop_hours BETWEEN 0 AND 8760
    AND (stop_hours = 0 OR (warn_hours > 0 AND stop_hours >= warn_hours))
  ) NOT VALID;
