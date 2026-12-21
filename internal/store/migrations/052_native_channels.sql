SET LOCAL lock_timeout = '5s';
ALTER TABLE im_links ADD COLUMN media boolean NOT NULL DEFAULT false,
 ADD COLUMN voice boolean NOT NULL DEFAULT false, ADD COLUMN progress boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT voice_needs_media CHECK(NOT voice OR (media AND answer));
ALTER TABLE im_messages ADD COLUMN card_ref text NOT NULL DEFAULT '',
 ADD COLUMN voice_state text NOT NULL DEFAULT '', ADD COLUMN stage text NOT NULL DEFAULT '', ADD COLUMN audio boolean NOT NULL DEFAULT false;
ALTER TABLE ai_media ADD COLUMN im_link_id bigint REFERENCES im_links(id);
CREATE TABLE im_native_files(
 id bigserial PRIMARY KEY, alias varchar(48) NOT NULL, link_id bigint NOT NULL REFERENCES im_links(id),
 event_key char(64) NOT NULL, message text NOT NULL, state text NOT NULL DEFAULT 'queued',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(alias,event_key)
);
CREATE INDEX im_native_claim ON im_native_files(id) WHERE state IN ('queued','running');
CREATE TABLE im_doc_tickets(
 digest char(64) PRIMARY KEY, link_id bigint NOT NULL REFERENCES im_links(id),
 fingerprint char(64) NOT NULL, expires_at timestamptz NOT NULL
);
CREATE INDEX im_doc_expiry ON im_doc_tickets(expires_at);
