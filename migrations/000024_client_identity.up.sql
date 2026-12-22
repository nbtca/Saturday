LOCK TABLE client_profile, event IN ACCESS EXCLUSIVE MODE;
DROP VIEW event_log_view, repair_created, event_view;
DROP VIEW client;
ALTER TABLE client_profile DROP COLUMN client_id;
CREATE VIEW event_view AS
SELECT id, number, model, phone, qq, contact_preference, problem,
       gmt_create, gmt_modified, size, coalesce(status::text,'') AS status,
       github_issue_id, github_issue_number, requester_id, assignee_id, closer_id
FROM event WHERE deleted_at IS NULL;
CREATE VIEW event_log_view AS
    SELECT l.* FROM event_log l JOIN event_view e ON e.id = l.event_id;
CREATE VIEW repair_created AS
    SELECT j.position, j.event_number AS event_id, j.occurred_at
    FROM repair_journal j JOIN event_view e ON e.id = j.event_id
    WHERE j.name = 'repair.created';
