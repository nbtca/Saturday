-- Keep the legacy client sequence and all profile defaults in place.
LOCK TABLE client, member, member_role_relation IN ACCESS EXCLUSIVE MODE;
DROP VIEW member_view;
CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    logto_id varchar(50) UNIQUE CHECK (btrim(logto_id) <> '')
);

-- Never match two local accounts through the empty Logto sentinel. The
-- upsert also serializes concurrent client creation and member provisioning.
CREATE FUNCTION account_for(subject text) RETURNS uuid LANGUAGE plpgsql AS $$
DECLARE result uuid;
BEGIN
    INSERT INTO users(logto_id)
    VALUES (CASE WHEN btrim(subject) <> '' THEN subject END)
    ON CONFLICT (logto_id) DO UPDATE SET logto_id = excluded.logto_id
    RETURNING id INTO result;
    RETURN result;
END;
$$;

ALTER TABLE client RENAME TO client_profile;
ALTER TABLE member RENAME TO member_profile;
ALTER TABLE member_profile RENAME COLUMN member_id TO student_id;
ALTER TABLE client_profile ADD COLUMN user_id uuid REFERENCES users(id);
ALTER TABLE member_profile ADD COLUMN user_id uuid REFERENCES users(id);
UPDATE client_profile SET user_id = account_for(logto_id);
UPDATE member_profile SET user_id = account_for(logto_id);

-- Duplicate subjects within either profile type must be reconciled before
-- rollout. A primary key violation aborts the migration without choosing a winner.
ALTER TABLE event DROP CONSTRAINT event_client_id_fkey;
ALTER TABLE client_profile DROP CONSTRAINT client_pkey,
    ADD UNIQUE(client_id), ADD PRIMARY KEY(user_id), DROP COLUMN logto_id;
ALTER TABLE event ADD CONSTRAINT event_client_id_fkey FOREIGN KEY(client_id)
    REFERENCES client_profile(client_id) ON UPDATE RESTRICT ON DELETE RESTRICT;

ALTER TABLE member_role_relation DROP CONSTRAINT member_role_relation_member_id_fkey;
ALTER TABLE member_profile DROP CONSTRAINT member_pkey,
    ADD UNIQUE(student_id), ADD PRIMARY KEY(user_id), DROP COLUMN logto_id;
ALTER TABLE member_role_relation RENAME TO user_role;
ALTER TABLE user_role ADD COLUMN user_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE;
UPDATE user_role r SET user_id = p.user_id FROM member_profile p WHERE p.student_id = r.member_id::bpchar;
ALTER TABLE user_role DROP COLUMN member_id, ADD PRIMARY KEY(user_id);

CREATE VIEW client AS
SELECT c.client_id, c.openid, c.gmt_create, c.gmt_modified, coalesce(u.logto_id,'') AS logto_id
FROM client_profile c JOIN users u ON u.id = c.user_id;

CREATE VIEW member_view AS
SELECT p.student_id AS member_id, p.alias, p.password, p.name, p.section, p.profile,
       p.phone, p.qq, p.avatar, p.created_by, p.gmt_create, p.gmt_modified,
       coalesce(r.role,'') AS role, coalesce(u.logto_id,'') AS logto_id,
       p.github_id, p.notification_preferences
FROM member_profile p JOIN users u ON u.id = p.user_id
LEFT JOIN user_role ur ON ur.user_id = p.user_id
LEFT JOIN role r ON r.role_id = ur.role_id;

-- A previously unbound member may already have a client account. All
-- member references follow the profile when it joins that existing user.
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
