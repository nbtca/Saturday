LOCK TABLE member_profile, users IN ACCESS EXCLUSIVE MODE;
ALTER TABLE users ADD COLUMN alias varchar(50) NOT NULL DEFAULT '', ADD COLUMN avatar varchar(255) NOT NULL DEFAULT '';
COMMENT ON COLUMN users.alias IS '昵称';
COMMENT ON COLUMN users.avatar IS '头像地址';

UPDATE users t
SET alias = coalesce(s.alias, ''), avatar = coalesce(s.avatar, '')
FROM member_profile s WHERE t.id = s.user_id;

CREATE OR REPLACE VIEW member_view AS
SELECT p.student_id AS member_id, u.alias, p.name, p.section, p.profile,
       p.phone, p.qq, u.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;

ALTER TABLE member_profile DROP COLUMN alias, DROP COLUMN avatar;
