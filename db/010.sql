BEGIN;
CREATE UNIQUE INDEX one_main_preview ON previews(owner_id,source)
 WHERE state <> 'Removed' AND source = 'main';
DROP INDEX one_preview;
COMMIT;
