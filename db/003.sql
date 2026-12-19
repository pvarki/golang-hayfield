BEGIN;
ALTER TABLE previews ADD COLUMN expires_on date;
GRANT INSERT(expires_on) ON previews TO preview_web;
COMMIT;
