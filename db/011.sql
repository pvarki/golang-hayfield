BEGIN;
ALTER TABLE previews ADD COLUMN infra_pin text CHECK (infra_pin ~ '^[1-9][0-9]{0,8}@[0-9a-f]{40}$');
GRANT INSERT(infra_pin) ON previews TO preview_web;
COMMIT;
