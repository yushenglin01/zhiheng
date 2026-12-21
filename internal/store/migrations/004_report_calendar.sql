-- Historical schedules continue running daily with a rolling date window.
SET LOCAL lock_timeout = '5s';
ALTER TABLE reports
  ADD COLUMN frequency text NOT NULL DEFAULT 'daily',
  ADD COLUMN run_day integer NOT NULL DEFAULT 0,
  ADD COLUMN window_mode text NOT NULL DEFAULT 'rolling' CHECK (window_mode IN ('rolling','previous_week','previous_month')),
  ADD CONSTRAINT report_recurrence CHECK (
    (frequency = 'daily' AND run_day = 0)
    OR (frequency = 'weekly' AND run_day BETWEEN 1 AND 7)
    OR (frequency = 'monthly' AND run_day BETWEEN 1 AND 31)
  );
CREATE INDEX reports_calendar ON reports (run_time,last_date) WHERE scheduled;
