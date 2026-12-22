# Shared user identity

`users.id` is the stable UUID for authentication, repair participation and directory entries. A user may have both a client profile and a membership. Only matching nonempty Logto subjects establish a shared account. WeChat-only clients remain independent. Never merge people by name, alias, phone or student number.

See [field visibility](field-visibility.md) and [ticket numbering](event-identity.md).

## Rollout from schema 17 or 18

The server runs all available migrations at startup. Pause writers, workers and old replicas before each database change. Use a maintenance window for exclusive locks. Build and test both Saturday revisions and Home before switching traffic. Keep automatic deployment on main in mind.

1. Take a restorable database backup and record the current schema version and application images. Preserve the webhook encryption key and auth configuration. Migration 18 removes the unused setting table. Its down script restores only the definition.
2. Run the checks below. Securely export the user-to-client number mapping after writes stop and before migration 24. Keep it outside source control. Archive subscription IDs, positions and attempts for comparison without exporting contact data or secrets.
3. Stage the compatibility build through migration 21 (commit `2fb2da6`). It adds UUIDs, bio, joinYear, membership visibility, soft deletion, invitation bodies, actions and the contact endpoint. Start the updated Home build alongside this API before reopening traffic. Old Home cannot obtain contacts from ordinary event responses. Old student-based directory fields remain exposed during this stage, so keep it short and access-controlled. Local JWTs use process-scoped keys. Reauthenticate after a restart and keep sessions on the issuing replica. Review auto-published profiles and cohort years before opening the directory.
4. Confirm the Home directory, volunteer filters, owner history and authorized callback with the new client. Invalidate cached bundles. Switch MCP consumers to userId for directory lookups and assigneeId for repair filters and assignments at the next cutover. Ticket numbers and opaque connected-profile IDs stay unchanged.
5. Stop traffic and dispatch again. Refresh the backup and mapping, then start the final build through migration 25. Migration 22 converts journal entries and subscriptions in place. Keep the original subscription IDs, credentials, leases and positions. Migration 23 combines actors with their acting role. Missing actors with empty legacy values stay unknown. Migration 24 retires numeric client IDs. Migration 25 removes student-based references and prevents moving memberships between users.
6. Confirm version 25 with dirty=false, compare counts and journal high-water marks, verify original owners, signed delivery and membership removal with a test account, then resume dispatch and traffic. Confirm no older replica can serve requests. Review previously published content separately.

## Preflight on versions 17–21

Run in a restricted database session. Investigate every nonzero count. Resolve ambiguous history from verified records before upgrading. Never convert an unresolved subscription to an empty filter. Pending account reconciliation must happen before removing the legacy binding function. Preserve both users' display choices when reconciling.

```sql
SELECT version, dirty FROM schema_migrations;
SELECT count(*) AS unresolved_assignments FROM (
    SELECT member_id FROM repair_journal UNION ALL SELECT member_id FROM repair_subscription
) a WHERE member_id<>'' AND NOT EXISTS
    (SELECT FROM member_profile WHERE student_id::text=a.member_id);
SELECT count(*) AS unresolved_actors FROM event_log
WHERE member_id<>'' AND actor_member_id IS NULL AND actor_client_id IS NULL;
SELECT count(*) AS unresolved_uploaders FROM event_photo WHERE member_id<>'' AND uploader_id IS NULL;
SELECT count(*) AS unresolved_creators FROM member_profile WHERE created_by<>'' AND creator_id IS NULL;
SELECT count(*) AS unresolved_invites FROM repair_invitation WHERE inviter_id IS NULL
    OR ((accepted_member IS NOT NULL OR accepted_subject IS NOT NULL) AND accepted_user_id IS NULL);
SELECT count(*), max(position) FROM repair_journal;
SELECT id,position,attempts FROM repair_subscription ORDER BY id;
```

Use psql in a protected directory with restrictive file permissions. Keep an encrypted copy until rollback is no longer needed.

```sql
\copy (SELECT user_id,client_id FROM client_profile ORDER BY client_id) TO 'client_rollback.csv' CSV HEADER
```

## Rollback to the compatibility build

Pause traffic and take a fresh snapshot. Use the same database and checkout for the complete rollback. The example assumes version 25, a clean migration record and psql launched from the repository root with the protected mapping available. Substitute an absolute path to the export. Check counts and the file provenance before executing. The temporary table must be loaded in the same session as the down migration. Newly created clients receive numbers above the exported maximum.

```sql
\set ON_ERROR_STOP on
BEGIN;
DO $$ BEGIN
 IF NOT EXISTS (SELECT FROM schema_migrations WHERE version=25 AND NOT dirty)
 THEN RAISE EXCEPTION 'expected clean schema 25'; END IF;
END $$;
CREATE TEMP TABLE client_rollback(user_id uuid PRIMARY KEY,client_id bigint UNIQUE NOT NULL);
\copy client_rollback FROM '/protected/client_rollback.csv' CSV HEADER
\i migrations/000025_membership_identity.down.sql
\i migrations/000024_client_identity.down.sql
\i migrations/000023_audit_actor.down.sql
\i migrations/000022_assignment_identity.down.sql
UPDATE schema_migrations SET version=21 WHERE version=25 AND NOT dirty;
COMMIT;
```

Restart only the compatibility image and updated Home. Revert MCP filters and verify pending deliveries. The legacy split actor columns cannot distinguish all admin actions or unknown and system actors. Preserve the snapshot for audit. Rolling back below 20 removes visibility and soft deletion and could republish members. Use an isolated restore with access disabled and reconcile post-backup writes before serving any earlier version. If a migration is dirty, inspect transaction state before changing the recorded version.

## Local verification

With Docker, Go, a prepared Home checkout, Node, npx and Playwright available, run the following from Saturday. The script creates two disposable PostgreSQL 17 databases. Logto and outbound webhook receivers are local test doubles.

```sh
go test -count=1 ./...
HOME_E2E_DIR=/absolute/path/to/Home sh scripts/test-mcp.sh
```

## Older deployments before migration 12

Run these checks on the legacy database. Resolve duplicate subjects within each table and missing assignees or closers before deployment. Review cross-table matches with the account administrator if the data may contain stale Logto bindings.

```sql
SELECT 'client' AS source, logto_id, count(*) FROM client
WHERE btrim(logto_id) <> '' GROUP BY logto_id HAVING count(*) > 1
UNION ALL
SELECT 'member', logto_id, count(*) FROM member
WHERE btrim(logto_id) <> '' GROUP BY logto_id HAVING count(*) > 1;

SELECT e.event_id, v.student_id FROM event e
CROSS JOIN LATERAL (VALUES (e.member_id), (e.closed_by)) v(student_id)
WHERE v.student_id <> '' AND NOT EXISTS
    (SELECT FROM member m WHERE m.member_id = v.student_id);

SELECT c.client_id, m.member_id FROM client c JOIN member m USING (logto_id)
WHERE btrim(c.logto_id) <> '';
```

The first two queries should return no rows. The third lists the profiles that will share one user. A duplicate within either profile type or a missing live reference aborts its migration. If the migration runner records a dirty version, verify the transaction rolled back and resolve the data conflict before restoring the last completed version and retrying.
