DROP TRIGGER check_membership_assignment ON event;
DROP FUNCTION check_membership_assignment();
DROP VIEW member_view;
CREATE VIEW member_view AS
SELECT p.student_id AS member_id, u.alias, p.name, p.section, u.bio AS profile,
       p.phone, p.qq, u.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;
ALTER TABLE member_profile DROP COLUMN visibility, DROP COLUMN join_year,
    DROP COLUMN deleted_at, DROP COLUMN deleted_by;
DROP TYPE member_visibility;
