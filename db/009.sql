BEGIN;
ALTER TABLE previews ADD COLUMN tf_started_at timestamptz, ADD COLUMN vm_up_at timestamptz;
GRANT UPDATE(tf_started_at,vm_up_at) ON previews TO preview_dispatcher;
COMMIT;
