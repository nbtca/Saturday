CREATE TABLE public.repair_created (
    position bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id bigint NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE FUNCTION public.record_repair_created() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- Allocate positions in commit order. Concurrent event IDs can commit out of
    -- order, which would let a poll advance past a still-uncommitted repair.
    LOCK TABLE public.repair_created IN SHARE ROW EXCLUSIVE MODE;
    INSERT INTO public.repair_created (event_id) VALUES (NEW.event_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER record_repair_created AFTER INSERT ON public.event
FOR EACH ROW EXECUTE FUNCTION public.record_repair_created();
