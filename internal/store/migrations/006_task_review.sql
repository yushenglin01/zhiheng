-- A task may point to a checked query definition, never a copied aggregate.
SET LOCAL lock_timeout = '5s';
ALTER TABLE tasks
 ADD COLUMN release_id bigint REFERENCES releases(id),
 ADD COLUMN plan text NOT NULL DEFAULT '',
 ADD COLUMN document_id bigint UNIQUE REFERENCES documents(id) ON DELETE SET NULL,
 ADD CONSTRAINT task_query_pair CHECK ((release_id IS NULL)=(plan=''));
