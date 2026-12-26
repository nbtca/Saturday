DROP TRIGGER stable_membership_id ON member_profile;
DROP FUNCTION stable_membership_id();
DROP VIEW event_log_view, repair_created, event_view;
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
