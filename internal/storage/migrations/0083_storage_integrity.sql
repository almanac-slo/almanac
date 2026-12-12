-- Receipt counts describe admission, even if lease processing later splits chunks.
ALTER TABLE public.almanac_backfill_jobs ADD COLUMN admitted_chunks integer CHECK (admitted_chunks > 0);
UPDATE public.almanac_backfill_jobs j SET admitted_chunks = counts.n
FROM (SELECT job_id, count(*) AS n FROM public.almanac_backfill_chunks GROUP BY job_id) counts
WHERE j.id = counts.job_id AND j.requested_by IS NOT NULL;

-- Validate once on publication, keeping grouping and scheduling off the JSON hot path.
ALTER TABLE public.almanac_slo_current_projections ALTER COLUMN performance_complete DROP EXPRESSION;
CREATE FUNCTION public.almanac_check_projection() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    stamp jsonb := NEW.payload->'generation';
BEGIN
    NEW.performance_complete := public.almanac_projection_performance_complete(NEW.payload)
        AND EXISTS (
            SELECT 1 FROM public.almanac_slo_derived_generations g
            WHERE g.id=NEW.generation_id AND g.slo_id=NEW.slo_id
              AND NEW.payload#>>'{slo,id}'=g.slo_id::text
              AND NEW.payload#>>'{slo,definition_revision}'=g.definition_revision::text
              AND stamp->>'generation_id'=g.id::text
              AND stamp->>'definition_revision'=g.definition_revision::text
              AND stamp->>'measurement_revision'=g.measurement_revision::text
              AND stamp->>'source_generation'=g.source_generation::text
              AND stamp->>'exclusion_revision'=g.exclusion_revision::text
              AND stamp->>'calculation_version'=g.calculation_version
              AND public.almanac_projection_deadline(stamp->>'evaluated_through')=g.evaluated_through
              AND public.almanac_projection_deadline(NEW.payload#>>'{current,evaluation_at}')=g.evaluated_through
              AND public.almanac_projection_deadline(stamp->>'retention_start')=g.retention_start
              AND public.almanac_projection_deadline(stamp->>'published_at')=g.published_at
        );
    RETURN NEW;
END;
$$;
CREATE TRIGGER almanac_check_projection BEFORE INSERT OR UPDATE ON public.almanac_slo_current_projections
    FOR EACH ROW EXECUTE FUNCTION public.almanac_check_projection();
UPDATE public.almanac_slo_current_projections SET payload=payload;
