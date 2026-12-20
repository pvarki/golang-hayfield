BEGIN;
-- NULL keeps existing UUID-derived hosts. Removed rows reserve their names.
ALTER TABLE previews ADD COLUMN pet_name text UNIQUE
 CHECK (pet_name ~ '^[a-z]{1,15}-[a-z]{1,15}$' AND pet_name NOT LIKE '%-kid' AND pet_name NOT LIKE 'prv-%');
GRANT INSERT(pet_name) ON previews TO preview_web;
COMMIT;
