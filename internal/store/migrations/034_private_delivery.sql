-- Existing bindings keep their original behaviour until re-paired.
SET LOCAL lock_timeout='5s';
ALTER TABLE im_links ADD COLUMN follow boolean NOT NULL DEFAULT false,
 ADD COLUMN groups_enabled boolean NOT NULL DEFAULT false,
 ADD COLUMN reports boolean NOT NULL DEFAULT false,
 ADD COLUMN reviews boolean NOT NULL DEFAULT false;
CREATE TABLE im_contexts (
 link_id bigint NOT NULL REFERENCES im_links(id),
 scope char(64) NOT NULL,
 latest bigint REFERENCES ai_runs(id), model_id bigint REFERENCES ai_models(id),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(link_id,scope)
);
ALTER TABLE im_messages ADD COLUMN topic varchar(24) NOT NULL DEFAULT '',
 ADD COLUMN workflow_id bigint REFERENCES ai_flow_runs(id),
 ADD COLUMN answered varchar(64) NOT NULL DEFAULT '',
 ADD CONSTRAINT im_workflow_consistent CHECK ((workflow_id IS NOT NULL)=(topic IN ('report','review'))) NOT VALID;
CREATE UNIQUE INDEX im_report_once ON im_messages(link_id,workflow_id,topic) WHERE workflow_id IS NOT NULL;

