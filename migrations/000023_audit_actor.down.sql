LOCK TABLE event_log, event_photo IN ACCESS EXCLUSIVE MODE;
DROP VIEW event_log_view;
ALTER TABLE event_log ADD COLUMN member_id character(10) DEFAULT '',
    ADD COLUMN actor_member_id uuid REFERENCES member_profile(user_id) ON UPDATE CASCADE,
    ADD COLUMN actor_client_id uuid REFERENCES client_profile(user_id),
    ADD CHECK (num_nonnulls(actor_member_id,actor_client_id)<=1);
UPDATE event_log l SET actor_member_id=actor_id,member_id=m.student_id
FROM member_profile m WHERE m.user_id=l.actor_id AND l.actor_role IN ('member','admin');
UPDATE event_log SET actor_client_id=actor_id WHERE actor_role='client';
DO $$ BEGIN
    IF EXISTS (SELECT FROM event_log WHERE actor_id IS NOT NULL AND actor_member_id IS NULL AND actor_client_id IS NULL)
    THEN RAISE EXCEPTION 'actor no longer has required profile'; END IF;
END $$;
ALTER TABLE event_log DROP COLUMN actor_id, DROP COLUMN actor_role;
DROP TYPE repair_actor_role;
CREATE INDEX event_log_actor_idx ON event_log(actor_member_id);
ALTER TABLE event_photo ADD COLUMN member_id character(10) NOT NULL DEFAULT '';
UPDATE event_photo p SET member_id=m.student_id FROM member_profile m WHERE m.user_id=p.uploader_id;
ALTER TABLE event_photo ALTER COLUMN member_id DROP DEFAULT;
CREATE VIEW event_log_view AS SELECT l.* FROM event_log l JOIN event_view e ON e.id=l.event_id;
