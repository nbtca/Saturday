-- Preserve existing positions and keep older polling servers reading only creations.
ALTER TABLE public.repair_created RENAME TO repair_journal;
ALTER TABLE public.repair_journal
    ADD COLUMN name text NOT NULL DEFAULT 'repair.created',
    ADD COLUMN member_id text NOT NULL DEFAULT '',
    ADD COLUMN status text NOT NULL DEFAULT '';
CREATE INDEX repair_journal_feed ON public.repair_journal (name, position);
CREATE VIEW public.repair_created AS
    SELECT position, event_id, occurred_at FROM public.repair_journal WHERE name = 'repair.created';

-- All writers take the same lock before allocating a position, including
-- updates to a different table in the same repair transaction.
CREATE OR REPLACE FUNCTION public.record_repair_created() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE public.repair_journal IN SHARE ROW EXCLUSIVE MODE;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO public.repair_journal (event_id) VALUES (NEW.event_id);
    END IF;
    IF btrim(NEW.member_id) <> '' AND
       (TG_OP = 'INSERT' OR NEW.member_id IS DISTINCT FROM OLD.member_id) THEN
        INSERT INTO public.repair_journal (event_id, name, member_id)
        VALUES (NEW.event_id, 'repair.assigned', btrim(NEW.member_id));
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER record_repair_assignment AFTER UPDATE OF member_id ON public.event
FOR EACH ROW WHEN (NEW.member_id IS DISTINCT FROM OLD.member_id AND btrim(NEW.member_id) <> '')
EXECUTE FUNCTION public.record_repair_created();

CREATE FUNCTION public.record_repair_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE public.repair_journal IN SHARE ROW EXCLUSIVE MODE;
    INSERT INTO public.repair_journal (event_id, name, status)
        SELECT NEW.event_id, 'repair.status_changed', status FROM public.event_status
        WHERE event_status_id = NEW.event_status_id;
    RETURN NEW;
END;
$$;
CREATE TRIGGER record_repair_status AFTER UPDATE OF event_status_id ON public.event_event_status_relation
FOR EACH ROW WHEN (NEW.event_status_id IS DISTINCT FROM OLD.event_status_id)
EXECUTE FUNCTION public.record_repair_status();

CREATE TABLE public.repair_subscription (
    id text PRIMARY KEY,
    owner_id text NOT NULL,
    endpoint_hash text NOT NULL,
    verified_at timestamptz NOT NULL,
    credentials bytea NOT NULL,
    name text NOT NULL,
    event_id bigint NOT NULL,
    member_id text NOT NULL,
    status text NOT NULL,
    position bigint NOT NULL,
    expires_at timestamptz NOT NULL,
    next_attempt timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    lease text NOT NULL DEFAULT ''
);
CREATE INDEX repair_subscription_owner ON public.repair_subscription(owner_id, endpoint_hash);
CREATE INDEX repair_subscription_due ON public.repair_subscription(next_attempt);
