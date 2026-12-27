LOCK TABLE event, member_profile, repair_journal, repair_subscription IN ACCESS EXCLUSIVE MODE;
DROP TRIGGER record_repair_changes ON event;
DROP FUNCTION record_repair_changes();

ALTER TABLE repair_journal ADD COLUMN member_id text NOT NULL DEFAULT '';
UPDATE repair_journal t SET member_id=m.student_id FROM member_profile m WHERE t.assignee_id=m.user_id;
ALTER TABLE repair_journal DROP COLUMN assignee_id;

ALTER TABLE repair_subscription ADD COLUMN member_id text NOT NULL DEFAULT '';
UPDATE repair_subscription t SET member_id=m.student_id FROM member_profile m WHERE t.assignee_id=m.user_id;
ALTER TABLE repair_subscription DROP COLUMN assignee_id;
ALTER TABLE repair_subscription ALTER COLUMN member_id DROP DEFAULT;
ALTER TABLE event ADD COLUMN member_id character(10) DEFAULT '';
-- Reconstruct the projection without generating revisions or notifications.
ALTER TABLE event DISABLE TRIGGER USER;
UPDATE event e SET member_id=m.student_id FROM member_profile m WHERE m.user_id=e.assignee_id;
ALTER TABLE event ENABLE TRIGGER USER;
CREATE FUNCTION project_assignment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.member_id := coalesce((SELECT student_id FROM member_profile WHERE user_id=NEW.assignee_id),'');
    RETURN NEW;
END;
$$;
CREATE TRIGGER project_assignment BEFORE INSERT OR UPDATE OF assignee_id, member_id ON event
FOR EACH ROW EXECUTE FUNCTION project_assignment();
CREATE FUNCTION record_repair_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL THEN RETURN NEW; END IF;
    IF TG_OP = 'UPDATE' AND NEW.status IS NOT DISTINCT FROM OLD.status AND
       (NEW.member_id IS NOT DISTINCT FROM OLD.member_id OR coalesce(btrim(NEW.member_id),'') = '') THEN
        RETURN NEW;
    END IF;
    -- Serialize position allocation until commit so polling cannot skip writes.
    LOCK TABLE repair_journal IN SHARE ROW EXCLUSIVE MODE;
    IF TG_OP = 'INSERT' THEN
        INSERT INTO repair_journal(event_id,event_number) VALUES (NEW.id,NEW.number);
    END IF;
    IF btrim(NEW.member_id) <> '' AND
       (TG_OP = 'INSERT' OR NEW.member_id IS DISTINCT FROM OLD.member_id) THEN
        INSERT INTO repair_journal(event_id,event_number,name,member_id)
        VALUES (NEW.id,NEW.number,'repair.assigned',btrim(NEW.member_id));
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.status IS DISTINCT FROM OLD.status THEN
        INSERT INTO repair_journal(event_id,event_number,name,status)
        VALUES (NEW.id,NEW.number,'repair.status_changed',NEW.status::text);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER record_repair_changes AFTER INSERT OR UPDATE OF assignee_id,member_id,status ON event
FOR EACH ROW EXECUTE FUNCTION record_repair_changes();
