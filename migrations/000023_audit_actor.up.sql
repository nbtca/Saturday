LOCK TABLE event_log, event_photo IN ACCESS EXCLUSIVE MODE;
-- A legacy value can refer to either namespace. Never guess from today's roles.
DO $$ BEGIN
    IF EXISTS (SELECT FROM event_log WHERE member_id<>'' AND actor_member_id IS NULL AND actor_client_id IS NULL)
       OR EXISTS (SELECT FROM event_photo WHERE member_id<>'' AND uploader_id IS NULL) THEN
        RAISE EXCEPTION 'unresolved legacy audit value, reconcile before upgrading';
    END IF;
END $$;
DROP VIEW event_log_view;
CREATE TYPE repair_actor_role AS ENUM ('client','member','admin','system','unknown');
ALTER TABLE event_log ADD COLUMN actor_id uuid REFERENCES users(id),
    ADD COLUMN actor_role repair_actor_role NOT NULL DEFAULT 'unknown';
UPDATE event_log SET actor_id=coalesce(actor_member_id,actor_client_id),
    actor_role=CASE
        WHEN actor_client_id IS NOT NULL THEN 'client'
        WHEN actor_member_id IS NULL THEN 'unknown'
        WHEN action IN ('close','reject','delete','restore','update') THEN 'admin'
        ELSE 'member' END::repair_actor_role;
ALTER TABLE event_log DROP COLUMN member_id, DROP COLUMN actor_member_id, DROP COLUMN actor_client_id,
    ADD CONSTRAINT repair_actor_known CHECK ((actor_role IN ('system','unknown')) = (actor_id IS NULL));
CREATE INDEX event_log_actor_idx ON event_log(actor_id);
ALTER TABLE event_photo DROP COLUMN member_id;
CREATE VIEW event_log_view AS SELECT l.* FROM event_log l JOIN event_view e ON e.id=l.event_id;
