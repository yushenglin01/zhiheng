SET LOCAL lock_timeout = '5s';
ALTER TABLE sessions ADD COLUMN issuer varchar(512) NOT NULL DEFAULT '';
CREATE TABLE oidc_identities(
 id bigserial PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 issuer varchar(512) NOT NULL CHECK (issuer <> ''),
 subject varchar(255) NOT NULL CHECK (subject <> ''),
 managed boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(issuer,subject), UNIQUE(user_id,issuer)
);
INSERT INTO oidc_identities(user_id,issuer,subject,managed,created_at)
 SELECT id,sso_issuer,sso_subject,true,created_at FROM users WHERE sso_issuer<>'';
UPDATE sessions s SET issuer=u.sso_issuer FROM users u WHERE u.id=s.user_id AND u.sso_issuer<>'';
