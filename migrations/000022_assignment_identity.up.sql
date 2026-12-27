LOCK TABLE event, member_profile, repair_journal, repair_subscription IN ACCESS EXCLUSIVE MODE;
DROP TRIGGER record_repair_changes ON event;
DROP FUNCTION record_repair_changes();

ALTER TABLE repair_journal ADD COLUMN assignee_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE repair_journal t SET assignee_id=m.user_id FROM member_profile m
WHERE t.member_id<>'' AND t.member_id=m.student_id::text;
DO $$ BEGIN
    IF EXISTS (SELECT FROM repair_journal WHERE member_id<>'' AND assignee_id IS NULL) THEN
        RAISE EXCEPTION 'unresolved assignment in repair_journal, reconcile before upgrading';
    END IF;
END $$;
ALTER TABLE repair_journal DROP COLUMN member_id;

ALTER TABLE repair_subscription ADD COLUMN assignee_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE repair_subscription t SET assignee_id=m.user_id FROM member_profile m
WHERE t.member_id<>'' AND t.member_id=m.student_id::text;
DO $$ BEGIN
    IF EXISTS (SELECT FROM repair_subscription WHERE member_id<>'' AND assignee_id IS NULL) THEN
        RAISE EXCEPTION 'unresolved assignment in repair_subscription, reconcile before upgrading';
    END IF;
END $$;
ALTER TABLE repair_subscription DROP COLUMN member_id;

DROP TRIGGER project_assignment ON event;
DROP FUNCTION project_assignment();
ALTER TABLE event DROP COLUMN member_id;
CREATE FUNCTION record_repair_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL THEN RETURN NEW; END IF;
    IF TG_OP = 'UPDATE' AND NEW.status IS NOT DISTINCT FROM OLD.status AND
       (NEW.assignee_id IS NOT DISTINCT FROM OLD.assignee_id OR NEW.assignee_id IS NULL) THEN
        RETURN NEW;
    END IF;
    -- Serialize position allocation until commit so polling cannot skip writes.
    LOCK TABLE repair_journal IN SHARE ROW EXCLUSIVE MODE;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO repair_journal(event_id,event_number) VALUES (NEW.id,NEW.number);
    END IF;
    IF NEW.assignee_id IS NOT NULL AND
       (TG_OP = 'INSERT' OR NEW.assignee_id IS DISTINCT FROM OLD.assignee_id) THEN
        INSERT INTO repair_journal(event_id,event_number,name,assignee_id)
        VALUES (NEW.id,NEW.number,'repair.assigned',NEW.assignee_id);
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.status IS DISTINCT FROM OLD.status THEN
        INSERT INTO repair_journal(event_id,event_number,name,status)
        VALUES (NEW.id,NEW.number,'repair.status_changed',NEW.status::text);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER record_repair_changes AFTER INSERT OR UPDATE OF assignee_id,status ON event
FOR EACH ROW EXECUTE FUNCTION record_repair_changes();
