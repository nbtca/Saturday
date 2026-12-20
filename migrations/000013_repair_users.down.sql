DROP TRIGGER set_member_creator ON member_profile;
DROP FUNCTION set_member_creator();
ALTER TABLE repair_invitation DROP COLUMN inviter_id, DROP COLUMN accepted_user_id;
ALTER TABLE member_profile DROP COLUMN creator_id;
ALTER TABLE event_photo DROP COLUMN uploader_id;
ALTER TABLE event_log DROP COLUMN actor_member_id, DROP COLUMN actor_client_id;
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_trigger WHERE tgrelid = 'event'::regclass AND tgname = 'project_assignment') THEN
        DROP TRIGGER project_assignment ON event;
        DROP FUNCTION project_assignment();
        CREATE OR REPLACE TRIGGER record_repair_assignment AFTER UPDATE OF member_id ON event
            FOR EACH ROW WHEN (NEW.member_id IS DISTINCT FROM OLD.member_id AND btrim(NEW.member_id) <> '')
            EXECUTE FUNCTION record_repair_created();
    END IF;
END;
$$;
ALTER TABLE event ADD COLUMN client_id bigint, ADD COLUMN IF NOT EXISTS member_id character(10) DEFAULT '',
    ADD COLUMN closed_by character(10) DEFAULT '';
UPDATE event e SET client_id = v.client_id, member_id = v.member_id, closed_by = v.closed_by
FROM event_view v WHERE v.event_id = e.event_id;
DROP VIEW event_view;
ALTER TABLE event DROP COLUMN requester_id, DROP COLUMN assignee_id, DROP COLUMN closer_id,
    ALTER COLUMN client_id SET NOT NULL, ADD CONSTRAINT event_client_id_fkey
    FOREIGN KEY(client_id) REFERENCES client_profile(client_id) ON UPDATE RESTRICT ON DELETE RESTRICT;
CREATE INDEX event_client_id_idx ON event(client_id);
CREATE INDEX IF NOT EXISTS event_member_id_idx ON event(member_id);
DROP FUNCTION member_uuid(bpchar);
CREATE VIEW public.event_view AS
 SELECT event.event_id,
    event.client_id,
    event.model,
    event.phone,
    event.qq,
    event.contact_preference,
    event.problem,
    event.member_id,
    event.closed_by,
    event.gmt_create,
    event.gmt_modified,
    event.size,
    COALESCE(event_status.status, ''::character varying) AS status,
    event.github_issue_id,
    event.github_issue_number
   FROM ((public.event
     LEFT JOIN public.event_event_status_relation ON ((event.event_id = event_event_status_relation.event_id)))
     LEFT JOIN public.event_status ON ((event_event_status_relation.event_status_id = event_status.event_status_id)));
