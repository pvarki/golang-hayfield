BEGIN;
ALTER TABLE previews ADD COLUMN le_staging boolean NOT NULL DEFAULT false;
GRANT INSERT(le_staging) ON previews TO preview_web;
COMMIT;
