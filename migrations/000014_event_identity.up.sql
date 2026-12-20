-- Run as one transaction while old application writers are stopped.
LOCK TABLE event, event_log, event_photo, event_event_status_relation,
    event_event_action_relation, repair_journal IN ACCESS EXCLUSIVE MODE;
DROP VIEW event_view, event_log_view, repair_created;
DROP TRIGGER record_repair_status ON event_event_status_relation;
DROP TRIGGER record_repair_assignment ON event;
DROP TRIGGER record_repair_created ON event;
DROP FUNCTION record_repair_status(), record_repair_created();

CREATE TYPE event_status_type AS ENUM ('open','accepted','cancelled','committed','closed');
CREATE TYPE event_action_type AS ENUM
    ('create','accept','cancel','commit','alterCommit','drop','close','reject','update','delete','restore');

ALTER TABLE event RENAME COLUMN event_id TO number;
ALTER TABLE event
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN status event_status_type,
    ADD COLUMN deleted_at timestamptz,
    ADD UNIQUE (number);

UPDATE event e SET status = s.status::event_status_type
FROM event_event_status_relation r JOIN event_status s USING (event_status_id)
WHERE r.event_id = e.number;

-- Preserve missing historical statuses without reopening the ticket.
ALTER TABLE event ALTER COLUMN status SET DEFAULT 'open';

-- Preserve incomplete historical logs without inventing a transition or actor.
ALTER TABLE event_log
    ADD COLUMN action event_action_type,
    ADD COLUMN from_status event_status_type,
    ADD COLUMN to_status event_status_type;
UPDATE event_log l SET action = a.action::event_action_type
FROM event_event_action_relation r JOIN event_action a USING (event_action_id)
WHERE r.event_log_id = l.event_log_id;

DROP TABLE event_event_status_relation, event_event_action_relation;
DROP TABLE event_status, event_action;

-- Use the existing identity sequence, including its current position.
ALTER TABLE event_log DROP CONSTRAINT event_log_event_id_fkey;
ALTER TABLE event DROP CONSTRAINT event_pkey, ADD PRIMARY KEY (id);
ALTER TABLE event_log ADD COLUMN repair_id uuid;
UPDATE event_log l SET repair_id = e.id FROM event e WHERE l.event_id = e.number;
ALTER TABLE event_log DROP COLUMN event_id;
ALTER TABLE event_log RENAME COLUMN repair_id TO event_id;
ALTER TABLE event_log ALTER COLUMN event_id SET NOT NULL, ADD FOREIGN KEY (event_id) REFERENCES event(id);
ALTER TABLE event_log ADD CONSTRAINT event_log_action_required CHECK (action IS NOT NULL) NOT VALID;
CREATE INDEX event_log_event_id_idx ON event_log(event_id);

ALTER TABLE event_photo ADD COLUMN repair_id uuid;
UPDATE event_photo p SET repair_id = e.id FROM event e WHERE p.event_id = e.number;
ALTER TABLE event_photo DROP COLUMN event_id;
ALTER TABLE event_photo RENAME COLUMN repair_id TO event_id;
ALTER TABLE event_photo ALTER COLUMN event_id SET NOT NULL, ADD FOREIGN KEY (event_id) REFERENCES event(id);
CREATE INDEX idx_event_photo_event_id ON event_photo(event_id);

-- Old journal entries may outlive hard-deleted tickets. Keep their original
-- numbers and positions, but never deliver them for a reused ticket number.
ALTER TABLE repair_journal RENAME COLUMN event_id TO event_number;
ALTER TABLE repair_journal ADD COLUMN event_id uuid REFERENCES event(id);
UPDATE repair_journal j SET event_id = e.id FROM event e WHERE e.number = j.event_number;
CREATE INDEX repair_journal_event_id_idx ON repair_journal(event_id);

CREATE VIEW event_view AS
SELECT e.id, e.number, c.client_id, e.model, e.phone, e.qq, e.contact_preference, e.problem,
       coalesce(m.student_id, ''::character(10)) AS member_id, coalesce(a.student_id, ''::character(10)) AS closed_by,
       e.gmt_create, e.gmt_modified, e.size, coalesce(e.status::text,'') AS status,
       e.github_issue_id, e.github_issue_number
FROM event e JOIN client_profile c ON c.user_id = e.requester_id
LEFT JOIN member_profile m ON m.user_id = e.assignee_id
LEFT JOIN member_profile a ON a.user_id = e.closer_id
WHERE e.deleted_at IS NULL;
CREATE VIEW event_log_view AS
    SELECT l.* FROM event_log l JOIN event_view e ON e.id = l.event_id;
CREATE VIEW repair_created AS
    SELECT j.position, j.event_number AS event_id, j.occurred_at
    FROM repair_journal j JOIN event_view e ON e.id = j.event_id
    WHERE j.name = 'repair.created';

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
