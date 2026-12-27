LOCK TABLE member_profile, users IN ACCESS EXCLUSIVE MODE;
ALTER TABLE users ADD COLUMN bio varchar(1000) NOT NULL DEFAULT '';
COMMENT ON COLUMN users.bio IS '个人简介';
UPDATE users t SET bio=coalesce(s.profile, '') FROM member_profile s WHERE t.id=s.user_id;

CREATE OR REPLACE VIEW member_view AS
SELECT p.student_id AS member_id, u.alias, p.name, p.section, u.bio AS profile,
       p.phone, p.qq, u.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;

ALTER TABLE member_profile DROP COLUMN profile;
