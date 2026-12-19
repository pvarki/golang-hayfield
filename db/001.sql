BEGIN;
CREATE ROLE preview_web NOLOGIN;
CREATE ROLE preview_dispatcher NOLOGIN;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE TABLE sessions (
 token bytea PRIMARY KEY, subject text NOT NULL, email text NOT NULL, expires timestamptz NOT NULL
);
CREATE TABLE login_attempts (
 token bytea PRIMARY KEY, nonce text NOT NULL, verifier text NOT NULL, expires timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON sessions, login_attempts TO preview_web;
CREATE TABLE previews (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 owner_id text NOT NULL, source text NOT NULL, revision text NOT NULL, digest text NOT NULL,
 created timestamptz NOT NULL DEFAULT now(),
 stop boolean NOT NULL DEFAULT false, deployed boolean NOT NULL DEFAULT false,
 state text NOT NULL DEFAULT 'Queued' CHECK(state IN ('Queued','Creating','Starting','Ready','Failed','Removing','Blocked','Removed')),
 due timestamptz NOT NULL DEFAULT now(), message text NOT NULL DEFAULT '',
 CHECK(length(owner_id) BETWEEN 1 AND 255 AND length(source) BETWEEN 1 AND 200),
 CHECK(revision ~ '^[0-9a-f]{40}$' AND digest ~ '^sha256:[0-9a-f]{64}$')
);
CREATE UNIQUE INDEX one_preview ON previews(owner_id,source) WHERE state <> 'Removed';
CREATE TABLE operations (
 preview uuid REFERENCES previews, destroy boolean NOT NULL,
 request jsonb NOT NULL, execution text NOT NULL DEFAULT '', result text NOT NULL DEFAULT '',
 PRIMARY KEY(preview,destroy)
);
GRANT SELECT ON previews TO preview_web,preview_dispatcher;
GRANT INSERT(owner_id,source,revision,digest) ON previews TO preview_web;
CREATE FUNCTION request_stop(who text, item uuid) RETURNS void
 LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog AS $$
 UPDATE public.previews SET stop=true, due=now() WHERE id=item AND owner_id=who AND state <> 'Removed'
$$;
REVOKE ALL ON FUNCTION request_stop(text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION request_stop(text,uuid) TO preview_web;
GRANT UPDATE(state,due,message,deployed) ON previews TO preview_dispatcher;
GRANT SELECT, INSERT, UPDATE(execution,result) ON operations TO preview_dispatcher;
COMMIT;
