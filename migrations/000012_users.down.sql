DROP FUNCTION bind_member(bpchar,text);
DROP VIEW member_view, client;
ALTER TABLE client_profile ADD COLUMN logto_id varchar(50) DEFAULT '';
ALTER TABLE member_profile ADD COLUMN logto_id varchar(50) DEFAULT '';
UPDATE client_profile p SET logto_id = coalesce(u.logto_id,'') FROM users u WHERE u.id = p.user_id;
UPDATE member_profile p SET logto_id = coalesce(u.logto_id,'') FROM users u WHERE u.id = p.user_id;
ALTER TABLE user_role ADD COLUMN member_id varchar(10);
UPDATE user_role r SET member_id = p.student_id FROM member_profile p WHERE r.user_id = p.user_id;
ALTER TABLE user_role DROP COLUMN user_id;
ALTER TABLE user_role RENAME TO member_role_relation;
ALTER TABLE event DROP CONSTRAINT event_client_id_fkey;
ALTER TABLE client_profile DROP COLUMN user_id, DROP CONSTRAINT client_profile_client_id_key;
ALTER TABLE client_profile RENAME TO client;
ALTER TABLE client ADD PRIMARY KEY(client_id);
ALTER TABLE event ADD CONSTRAINT event_client_id_fkey FOREIGN KEY(client_id)
    REFERENCES client(client_id) ON UPDATE RESTRICT ON DELETE RESTRICT;
ALTER TABLE member_profile DROP COLUMN user_id, DROP CONSTRAINT member_profile_student_id_key;
ALTER TABLE member_profile RENAME TO member;
ALTER TABLE member RENAME COLUMN student_id TO member_id;
ALTER TABLE member ADD PRIMARY KEY(member_id);
ALTER TABLE member_role_relation ADD PRIMARY KEY(member_id),
    ADD FOREIGN KEY(member_id) REFERENCES member(member_id);
DROP FUNCTION account_for(text);
DROP TABLE users;
CREATE OR REPLACE VIEW public.member_view AS
 SELECT member.member_id,
    member.alias,
    member.password,
    member.name,
    member.section,
    member.profile,
    member.phone,
    member.qq,
    member.avatar,
    member.created_by,
    member.gmt_create,
    member.gmt_modified,
    COALESCE(role.role, ''::character varying) AS role,
    member.logto_id,
    member.github_id,
    member.notification_preferences
   FROM ((public.member
     LEFT JOIN public.member_role_relation ON ((member.member_id = (member_role_relation.member_id)::bpchar)))
     LEFT JOIN public.role ON ((member_role_relation.role_id = role.role_id)));

