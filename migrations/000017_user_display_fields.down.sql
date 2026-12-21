LOCK TABLE member_profile, users IN ACCESS EXCLUSIVE MODE;
ALTER TABLE member_profile ADD COLUMN alias varchar(50) DEFAULT '', ADD COLUMN avatar varchar(255) DEFAULT '';
COMMENT ON COLUMN member_profile.alias IS '昵称';
COMMENT ON COLUMN member_profile.avatar IS '头像地址';

UPDATE member_profile t
SET alias = coalesce(s.alias, ''), avatar = coalesce(s.avatar, '')
FROM users s WHERE t.user_id = s.id;

CREATE OR REPLACE VIEW member_view AS
SELECT p.student_id AS member_id, p.alias, p.name, p.section, p.profile,
       p.phone, p.qq, p.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;

ALTER TABLE users DROP COLUMN alias, DROP COLUMN avatar;
