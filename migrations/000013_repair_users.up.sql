LOCK TABLE event, event_log, event_photo, member_profile, repair_invitation IN ACCESS EXCLUSIVE MODE;
DROP VIEW event_view;

-- A missing live assignment must never silently turn into an unassigned repair.
CREATE FUNCTION member_uuid(student bpchar) RETURNS uuid LANGUAGE plpgsql STABLE AS $$
DECLARE result uuid;
BEGIN
    IF student IS NULL OR student = '' THEN RETURN NULL; END IF;
    SELECT user_id INTO STRICT result FROM member_profile WHERE student_id = student;
    RETURN result;
END;
$$;

ALTER TABLE event
    ADD COLUMN requester_id uuid REFERENCES client_profile(user_id),
    ADD COLUMN assignee_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE,
    ADD COLUMN closer_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE event e SET requester_id = c.user_id, assignee_id = member_uuid(e.member_id),
    closer_id = member_uuid(e.closed_by)
FROM client_profile c WHERE e.client_id = c.client_id;
ALTER TABLE event ALTER COLUMN requester_id SET NOT NULL,
    DROP COLUMN client_id, DROP COLUMN closed_by;

-- The optional assignment journal (migration 11) consumes NEW.member_id.
-- Keep a derived copy only on installations with that trigger. A UUID
-- change due to account binding must not publish a second assignment.
DO $migration$
BEGIN
    IF EXISTS (SELECT FROM pg_trigger WHERE tgrelid = 'event'::regclass
               AND tgname = 'record_repair_assignment') THEN
        CREATE FUNCTION project_assignment() RETURNS trigger LANGUAGE plpgsql AS $body$
        BEGIN
            NEW.member_id := coalesce((SELECT student_id FROM member_profile WHERE user_id = NEW.assignee_id), '');
            RETURN NEW;
        END;
        $body$;
        CREATE TRIGGER project_assignment BEFORE INSERT OR UPDATE OF assignee_id, member_id ON event
            FOR EACH ROW EXECUTE FUNCTION project_assignment();
        CREATE OR REPLACE TRIGGER record_repair_assignment AFTER UPDATE ON event
            FOR EACH ROW WHEN (NEW.member_id IS DISTINCT FROM OLD.member_id AND btrim(NEW.member_id) <> '')
            EXECUTE FUNCTION record_repair_created();
    ELSE
        ALTER TABLE event DROP COLUMN member_id;
    END IF;
END;
$migration$;
CREATE INDEX event_requester_idx ON event(requester_id);
CREATE INDEX event_assignee_idx ON event(assignee_id);

CREATE VIEW event_view AS
SELECT e.event_id, c.client_id, e.model, e.phone, e.qq, e.contact_preference, e.problem,
       coalesce(m.student_id, ''::character(10)) AS member_id, coalesce(a.student_id, ''::character(10)) AS closed_by,
       e.gmt_create, e.gmt_modified, e.size, coalesce(s.status,'') AS status,
       e.github_issue_id, e.github_issue_number
FROM event e JOIN client_profile c ON c.user_id = e.requester_id
LEFT JOIN member_profile m ON m.user_id = e.assignee_id
LEFT JOIN member_profile a ON a.user_id = e.closer_id
LEFT JOIN event_event_status_relation es ON es.event_id = e.event_id
LEFT JOIN event_status s ON s.event_status_id = es.event_status_id;

-- Preserve legacy audit values verbatim, including actors no longer in the
-- directory. Separate foreign keys distinguish the two numeric namespaces.
ALTER TABLE event_log
    ADD COLUMN actor_member_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE,
    ADD COLUMN actor_client_id uuid REFERENCES client_profile(user_id),
    ADD CHECK (num_nonnulls(actor_member_id, actor_client_id) <= 1);
UPDATE event_log l SET actor_client_id = e.requester_id
FROM event_log_view v JOIN event e ON e.event_id = v.event_id
JOIN client_profile c ON c.user_id = e.requester_id
WHERE l.event_log_id = v.event_log_id AND (v.action IN ('create','cancel')
    OR (v.action = 'update' AND v.member_id::text = c.client_id::text
        AND NOT EXISTS (SELECT FROM member_profile WHERE student_id = v.member_id)));
UPDATE event_log l SET actor_member_id = p.user_id
FROM event_log_view v JOIN member_profile p ON p.student_id = v.member_id
JOIN event e ON e.event_id = v.event_id
JOIN client_profile c ON c.user_id = e.requester_id
WHERE l.event_log_id = v.event_log_id AND v.member_id <> ''
    AND v.action NOT IN ('create','cancel')
    AND (v.action <> 'update' OR v.member_id::text <> c.client_id::text OR p.user_id = c.user_id);
CREATE INDEX event_log_actor_idx ON event_log(actor_member_id);

ALTER TABLE event_photo ADD COLUMN uploader_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE event_photo f SET uploader_id = p.user_id FROM member_profile p
WHERE f.member_id = p.student_id AND f.member_id <> '';

ALTER TABLE member_profile ADD COLUMN creator_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE member_profile m SET creator_id = p.user_id FROM member_profile p
WHERE m.created_by = p.student_id AND m.created_by <> '';

ALTER TABLE repair_invitation
    ADD COLUMN inviter_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE,
    ADD COLUMN accepted_user_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE repair_invitation i SET inviter_id = p.user_id FROM member_profile p
WHERE i.invited_by = p.student_id::text AND i.invited_by <> '';
UPDATE repair_invitation i SET accepted_user_id = p.user_id FROM member_profile p
JOIN users u ON u.id = p.user_id
WHERE i.accepted_member = p.student_id::text AND i.accepted_subject = u.logto_id;

-- Self-registration refers to the profile being inserted.
CREATE FUNCTION set_member_creator() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.created_by = NEW.student_id THEN
        NEW.creator_id := NEW.user_id;
    ELSIF NEW.created_by <> '' THEN
        SELECT user_id INTO NEW.creator_id FROM member_profile WHERE student_id = NEW.created_by;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER set_member_creator BEFORE INSERT ON member_profile
FOR EACH ROW EXECUTE FUNCTION set_member_creator();
