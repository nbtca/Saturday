LOCK TABLE member_profile, repair_invitation IN ACCESS EXCLUSIVE MODE;
DROP VIEW member_view;
ALTER TABLE member_profile ADD COLUMN created_by character(10) DEFAULT '';
UPDATE member_profile m SET created_by=p.student_id FROM member_profile p WHERE p.user_id=m.creator_id;
ALTER TABLE repair_invitation ADD COLUMN invited_by text, ADD COLUMN accepted_member text,
    ADD COLUMN accepted_subject text, ALTER COLUMN inviter_id DROP NOT NULL;
UPDATE repair_invitation i SET invited_by=p.student_id FROM member_profile p WHERE p.user_id=i.inviter_id;
ALTER TABLE repair_invitation ALTER COLUMN invited_by SET NOT NULL;
UPDATE repair_invitation i SET accepted_member=p.student_id, accepted_subject=u.logto_id
FROM member_profile p JOIN users u ON u.id=p.user_id WHERE p.user_id=i.accepted_user_id;
CREATE OR REPLACE VIEW member_view AS
SELECT p.student_id AS member_id, u.alias, p.name, p.section, u.bio AS profile,
       p.phone, p.qq, u.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences, p.user_id, p.visibility,
       p.join_year, p.deleted_at
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;

CREATE OR REPLACE FUNCTION stable_membership_id() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE FUNCTION member_uuid(student bpchar) RETURNS uuid LANGUAGE plpgsql STABLE AS $$
DECLARE result uuid;
BEGIN
    IF student IS NULL OR student = '' THEN RETURN NULL; END IF;
    SELECT user_id INTO STRICT result FROM member_profile WHERE student_id = student;
    RETURN result;
END;
$$;

CREATE FUNCTION set_member_creator() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.created_by = NEW.student_id THEN
        NEW.creator_id := NEW.user_id;
    ELSIF NEW.created_by <> '' THEN
        SELECT user_id INTO NEW.creator_id FROM member_profile WHERE student_id = NEW.created_by;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER set_member_creator BEFORE INSERT ON member_profile
FOR EACH ROW EXECUTE FUNCTION set_member_creator();
CREATE FUNCTION bind_member(student bpchar, subject text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE old_id uuid; existing text; target uuid;
BEGIN
    SELECT u.id, u.logto_id INTO STRICT old_id, existing
    FROM member_profile p JOIN users u ON u.id = p.user_id
    WHERE p.student_id = student FOR UPDATE;
    IF existing = subject OR (existing IS NULL AND coalesce(subject,'') = '') THEN
        RETURN;
    END IF;
    IF existing IS NOT NULL OR coalesce(btrim(subject),'') = '' THEN
        RAISE EXCEPTION 'cannot replace an existing identity';
    END IF;
    IF EXISTS (SELECT FROM client_profile WHERE user_id = old_id) THEN
        RAISE EXCEPTION 'cannot reassign a linked client';
    END IF;
    SELECT id INTO target FROM users WHERE logto_id = subject FOR UPDATE;
    IF target IS NULL THEN
        UPDATE users SET logto_id = subject WHERE id = old_id;
        RETURN;
    END IF;
    UPDATE member_profile SET user_id = target WHERE user_id = old_id;
    DELETE FROM users WHERE id = old_id;
END;
$$;
