BEGIN;
-- NULL preserves the original zone for existing instances and older web revisions.
ALTER TABLE previews ADD COLUMN dns_zone text
 CHECK (dns_zone IS NULL OR dns_zone = 'solution.dev.pvarki.fi' AND pet_name IS NOT NULL);
GRANT INSERT(dns_zone) ON previews TO preview_web;
COMMIT;
