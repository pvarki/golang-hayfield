BEGIN;
-- NULL for old previews. Never guess which signer an existing deployment trusts.
ALTER TABLE previews ADD COLUMN enrollment_version text UNIQUE
 CHECK (enrollment_version ~ '^[0-9a-f]{32}$');
GRANT UPDATE(enrollment_version) ON previews TO preview_dispatcher;
COMMIT;
