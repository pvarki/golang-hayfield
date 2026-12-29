BEGIN;
ALTER TABLE previews ADD COLUMN k8s_first_ready_at jsonb NOT NULL DEFAULT '{}';

-- The web role cannot read deployment requests or update previews directly.
CREATE FUNCTION report_readiness(item uuid, token text, times jsonb) RETURNS boolean
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog AS $$
 WITH saved AS (
   UPDATE public.previews p SET k8s_first_ready_at = times || p.k8s_first_ready_at
   FROM public.operations o
   WHERE p.id=item AND o.preview=p.id AND NOT o.destroy
     AND o.request->>'ReadinessToken'=token AND token<>''
     AND p.state IN ('Creating','Starting','Ready') AND NOT p.stop
     AND p.created > now() - interval '24 hours'
     AND (SELECT count(*) FROM jsonb_object_keys(times || p.k8s_first_ready_at)) <= 512
   RETURNING p.id
 )
 SELECT EXISTS (SELECT FROM saved)
$$;
REVOKE ALL ON FUNCTION report_readiness(uuid,text,jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION report_readiness(uuid,text,jsonb) TO preview_web;
COMMIT;
