SET LOCAL lock_timeout='5s';
CREATE TABLE feature_rollouts(
 code text PRIMARY KEY CHECK (code IN ('wikiJobs','chatCreation','designAssistant')),
 mode text NOT NULL DEFAULT 'all' CHECK (mode IN ('all','off','selected')),
 user_ids jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(user_ids)='array' AND jsonb_array_length(user_ids)<=200),
 book_ids jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(book_ids)='array' AND jsonb_array_length(book_ids)<=200),
 revision bigint NOT NULL DEFAULT 1,
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK (code='wikiJobs' OR book_ids='[]'),
 CHECK ((mode='selected')=(user_ids<>'[]' OR book_ids<>'[]'))
);
INSERT INTO feature_rollouts(code) VALUES ('wikiJobs'),('chatCreation'),('designAssistant');
