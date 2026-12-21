-- Authorization diffs are append-only and separate from normal event lists.
SET LOCAL lock_timeout = '5s';
CREATE TABLE access_changes (
    event_id bigint PRIMARY KEY REFERENCES events(id) ON DELETE RESTRICT,
    previous jsonb NOT NULL,
    current_state jsonb NOT NULL
);
