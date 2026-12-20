DROP TABLE public.repair_subscription;
DROP TRIGGER record_repair_status ON public.event_event_status_relation;
DROP FUNCTION public.record_repair_status();
DROP TRIGGER record_repair_assignment ON public.event;
DROP VIEW public.repair_created;
DROP INDEX public.repair_journal_feed;
DELETE FROM public.repair_journal WHERE name <> 'repair.created';
ALTER TABLE public.repair_journal DROP COLUMN name, DROP COLUMN member_id, DROP COLUMN status;
ALTER TABLE public.repair_journal RENAME TO repair_created;
CREATE OR REPLACE FUNCTION public.record_repair_created() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE public.repair_created IN SHARE ROW EXCLUSIVE MODE;
    INSERT INTO public.repair_created (event_id) VALUES (NEW.event_id);
    RETURN NEW;
END;
$$;
