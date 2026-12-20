ALTER TABLE event ADD COLUMN revision bigint NOT NULL DEFAULT 1;
CREATE FUNCTION bump_ticket_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.revision := OLD.revision + 1;
    RETURN NEW;
END;
$$;
CREATE TRIGGER bump_ticket_revision BEFORE UPDATE ON event
FOR EACH ROW EXECUTE FUNCTION bump_ticket_revision();

CREATE TABLE repair_receipt (
    principal text NOT NULL,
    request_id uuid NOT NULL,
    digest bytea NOT NULL,
    ticket uuid NOT NULL REFERENCES event(id) ON DELETE CASCADE,
    PRIMARY KEY(principal,request_id)
);
CREATE TABLE repair_feedback (
    log_id bigint PRIMARY KEY REFERENCES event_log(event_log_id) ON DELETE CASCADE,
    reason text NOT NULL
);

ALTER TABLE repair_journal ADD COLUMN recipient uuid;
ALTER TABLE repair_subscription ADD COLUMN recipient text NOT NULL DEFAULT '';
CREATE FUNCTION record_personal_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL OR OLD.deleted_at IS NOT NULL OR
       (NEW.status IS NOT DISTINCT FROM OLD.status AND NEW.assignee_id IS NOT DISTINCT FROM OLD.assignee_id)
       THEN RETURN NEW; END IF;
    LOCK TABLE repair_journal IN SHARE ROW EXCLUSIVE MODE;
    INSERT INTO repair_journal(event_id,event_number,name,recipient,status)
    VALUES (NEW.id,NEW.number,'repair.request_updated',NEW.requester_id,NEW.status::text);
    IF NEW.assignee_id IS DISTINCT FROM OLD.assignee_id THEN
        INSERT INTO repair_journal(event_id,event_number,name,recipient,status)
        SELECT NEW.id,NEW.number,'repair.assignment_changed',who,change
        FROM (VALUES (OLD.assignee_id,'lost'),(NEW.assignee_id,'gained')) AS changes(who,change)
        WHERE who IS NOT NULL;
    END IF;
    IF OLD.status='committed' AND NEW.status IN ('accepted','closed') THEN
        INSERT INTO repair_journal(event_id,event_number,name,recipient,status)
        VALUES (NEW.id,NEW.number,'repair.reviewed',NEW.assignee_id,
            CASE WHEN NEW.status='closed' THEN 'closed' ELSE 'returned' END);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER record_personal_changes AFTER UPDATE OF assignee_id,status ON event
FOR EACH ROW EXECUTE FUNCTION record_personal_changes();

CREATE FUNCTION record_review_ready() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE ticket event%ROWTYPE;
BEGIN
    IF TG_TABLE_NAME='event_photo' THEN
        UPDATE event SET gmt_modified=now() WHERE id=coalesce(NEW.event_id,OLD.event_id) RETURNING * INTO ticket;
    ELSE
        SELECT * INTO ticket FROM event WHERE id=NEW.event_id;
    END IF;
    IF ticket.status='committed' AND ticket.deleted_at IS NULL THEN
        LOCK TABLE repair_journal IN SHARE ROW EXCLUSIVE MODE;
        INSERT INTO repair_journal(event_id,event_number,name)
        VALUES (ticket.id,ticket.number,'repair.review_ready');
    END IF;
    RETURN NULL;
END;
$$;
CREATE TRIGGER review_report AFTER INSERT ON event_log
FOR EACH ROW WHEN (NEW.action IN ('commit','alterCommit')) EXECUTE FUNCTION record_review_ready();
CREATE TRIGGER review_photo AFTER INSERT OR DELETE ON event_photo
FOR EACH ROW EXECUTE FUNCTION record_review_ready();
