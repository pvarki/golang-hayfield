BEGIN;
ALTER TABLE previews ADD COLUMN comment varchar(300) NOT NULL DEFAULT '';
GRANT INSERT(comment) ON previews TO preview_web;
COMMIT;
