CREATE TYPE member_visibility AS ENUM ('public','members','private');
ALTER TABLE member_profile
    ADD COLUMN visibility member_visibility NOT NULL DEFAULT 'private',
    ADD COLUMN join_year smallint DEFAULT extract(year FROM current_date) CHECK (join_year BETWEEN 1900 AND 9999),
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN deleted_by uuid REFERENCES users(id);

-- Use the recorded association registration date. Never infer a year from a student number.
UPDATE member_profile SET join_year=extract(year FROM gmt_create);
UPDATE member_profile p SET visibility='public'
FROM user_role ur JOIN role r USING(role_id) JOIN users u ON u.id=ur.user_id
WHERE ur.user_id=p.user_id AND r.role IN ('member','admin')
  AND p.student_id NOT IN ('0000000000','2333333333')
  AND strpos(u.alias,trim(p.student_id))=0 AND strpos(u.avatar,trim(p.student_id))=0
  AND strpos(u.bio,trim(p.student_id))=0;

CREATE OR REPLACE VIEW member_view AS
SELECT p.student_id AS member_id, u.alias, p.name, p.section, u.bio AS profile,
       p.phone, p.qq, u.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences, p.user_id, p.visibility,
       p.join_year, p.deleted_at
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;

-- Serialize assignment with membership removal. Historical assignments remain intact.
CREATE FUNCTION check_membership_assignment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.assignee_id IS NOT NULL AND NEW.deleted_at IS NULL
       AND NEW.status IN ('accepted','committed') THEN
        PERFORM 1 FROM member_profile WHERE user_id=NEW.assignee_id AND deleted_at IS NULL FOR SHARE;
        IF NOT FOUND THEN RAISE EXCEPTION 'membership is unavailable'; END IF;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER check_membership_assignment BEFORE INSERT OR UPDATE OF assignee_id,status,deleted_at
ON event FOR EACH ROW EXECUTE FUNCTION check_membership_assignment();
