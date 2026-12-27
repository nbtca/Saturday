LOCK TABLE member_profile, repair_invitation IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
    IF EXISTS (SELECT FROM member_profile WHERE created_by<>'' AND creator_id IS NULL)
        OR EXISTS (SELECT FROM repair_invitation WHERE inviter_id IS NULL OR
            ((accepted_member IS NOT NULL OR accepted_subject IS NOT NULL) AND accepted_user_id IS NULL))
    THEN RAISE EXCEPTION 'unresolved creator or invitation, reconcile before upgrading'; END IF;
END $$;
DROP VIEW member_view;
DROP TRIGGER set_member_creator ON member_profile;
DROP FUNCTION set_member_creator(), bind_member(bpchar,text), member_uuid(bpchar);
ALTER TABLE member_profile DROP COLUMN created_by;
ALTER TABLE repair_invitation DROP COLUMN invited_by, DROP COLUMN accepted_member,
    DROP COLUMN accepted_subject, ALTER COLUMN inviter_id SET NOT NULL;
CREATE OR REPLACE FUNCTION stable_membership_id() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'cannot reassign membership';
END;
$$;
CREATE OR REPLACE VIEW member_view AS
SELECT p.student_id, u.alias, p.name, p.section, u.bio,
       p.phone, p.qq, u.avatar, coalesce(p.creator_id::text,'') AS creator_id, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences, p.user_id, p.visibility,
       p.join_year, p.deleted_at
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;
