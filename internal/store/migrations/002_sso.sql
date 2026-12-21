-- Upgrade in a maintenance window. The app's migrator wraps this file in a
-- transaction. Fail quickly if an active writer blocks the users table lock.
SET LOCAL lock_timeout = '5s';
ALTER TABLE users
    ADD COLUMN sso_issuer varchar(512) NOT NULL DEFAULT '',
    ADD COLUMN sso_subject varchar(255) NOT NULL DEFAULT '',
    ADD CONSTRAINT users_sso_pair CHECK ((sso_issuer = '') = (sso_subject = ''));
CREATE UNIQUE INDEX users_sso_identity ON users (sso_issuer, sso_subject) WHERE sso_subject <> '';
