BEGIN;
ALTER TABLE previews ADD COLUMN service_first_healthy_at jsonb NOT NULL DEFAULT '{}';
GRANT UPDATE(service_first_healthy_at) ON previews TO preview_dispatcher;
COMMIT;
