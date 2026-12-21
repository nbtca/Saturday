DROP VIEW member_view;
-- Old credentials cannot be recovered. Never enable empty-password login.
ALTER TABLE member_profile ADD COLUMN password varchar(50) DEFAULT gen_random_uuid()::text;

CREATE VIEW member_view AS
SELECT p.student_id AS member_id, p.alias, p.password, p.name, p.section, p.profile,
       p.phone, p.qq, p.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;
