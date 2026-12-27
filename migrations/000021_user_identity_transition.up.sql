-- Append UUIDs for the transition. Existing readers can keep using their columns.
CREATE OR REPLACE VIEW event_view AS
SELECT e.id, e.number, c.client_id, e.model, e.phone, e.qq, e.contact_preference, e.problem,
       coalesce(m.student_id, ''::character(10)) AS member_id, coalesce(a.student_id, ''::character(10)) AS closed_by,
       e.gmt_create, e.gmt_modified, e.size, coalesce(e.status::text,'') AS status,
       e.github_issue_id, e.github_issue_number, e.requester_id, e.assignee_id, e.closer_id
FROM event e JOIN client_profile c ON c.user_id = e.requester_id
LEFT JOIN member_profile m ON m.user_id = e.assignee_id
LEFT JOIN member_profile a ON a.user_id = e.closer_id
WHERE e.deleted_at IS NULL;

-- A published user ID is stable. Resolve duplicate accounts before publication.
CREATE FUNCTION stable_membership_id() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.visibility <> 'private' OR EXISTS (
        SELECT FROM user_role ur JOIN role r USING(role_id)
        WHERE ur.user_id=OLD.user_id AND r.role IN ('member','admin')
    ) THEN
        RAISE EXCEPTION 'cannot reassign an established membership';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER stable_membership_id BEFORE UPDATE OF user_id ON member_profile
FOR EACH ROW WHEN (OLD.user_id IS DISTINCT FROM NEW.user_id) EXECUTE FUNCTION stable_membership_id();
