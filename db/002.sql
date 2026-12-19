BEGIN;
ALTER TABLE previews ADD COLUMN owner_email text, ADD COLUMN stop_requested_by text;
GRANT INSERT(owner_email) ON previews TO preview_web;

-- Every authenticated Workspace member may stop a preview. Preserve the first request.
CREATE OR REPLACE FUNCTION request_stop(who text, item uuid) RETURNS void
 LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog AS $$
 UPDATE public.previews SET stop=true, due=now(), stop_requested_by=who
 WHERE id=item AND NOT stop AND state IN ('Queued','Creating','Starting','Ready','Failed')
 AND length(who)>0
$$;
COMMIT;
