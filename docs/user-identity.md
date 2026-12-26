# Shared user identity

`users.id` is the stable UUID for authentication, repair participation and directory entries. A user may have both a client profile and a membership. Only matching nonempty Logto subjects establish a shared account. WeChat-only clients remain independent. Never merge people by name, alias, phone or student number.

See [field visibility](field-visibility.md) and [ticket numbering](event-identity.md).

## Rollout from schema 17 or 18

The server runs all available migrations at startup. Pause writers, workers and old replicas before each database change. Use a maintenance window for exclusive locks. Build and test both Saturday revisions and Home before switching traffic. Keep automatic deployment on main in mind.

1. Take a restorable database backup and record the current schema version and application images. Preserve the webhook encryption key and auth configuration. Migration 18 removes the unused setting table. Its down script restores only the definition.
2. Run the checks below. Archive subscription IDs, positions and attempts for comparison without exporting contact data or secrets.
3. Deploy Saturday with migrations through 25. Migration 22 converts journal entries and subscriptions in place. Migration 23 combines actors with their acting role. Migration 24 moves numeric client IDs to v2_client for installed clients and rollback. Migration 25 removes student-based references and prevents moving memberships between users.
4. Confirm version 25 with dirty=false, compare counts and journal positions and review auto-published profiles. Test V2 through both the explicit and stripped routes. Verify the V3 specification includes /me and /events/{EventId}/contact through Traefik before deploying Home. See [routing](api/index.md).
5. Check Home directory, assignments and authorized callback. Switch MCP consumers to userId and assigneeId. Verify signed delivery, membership removal and existing owners before resuming dispatch and traffic. Local JWTs use process-scoped keys and require reauthentication after restart.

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

## Rollback

Pause traffic, stop dispatch and take a fresh snapshot. Roll back Home to the V2 build before removing the V3 routes. The SQL below restores schema 21 for the intermediate Saturday image at commit 2fb2da6. Use it only in isolation for recovery. The down migration restores numeric client IDs directly from v2_client.

```sql
\set ON_ERROR_STOP on
BEGIN;
DO $$ BEGIN
 IF NOT EXISTS (SELECT FROM schema_migrations WHERE version=25 AND NOT dirty)
 THEN RAISE EXCEPTION 'expected clean schema 25'; END IF;
END $$;
\i migrations/000025_membership_identity.down.sql
\i migrations/000024_client_identity.down.sql
\i migrations/000023_audit_actor.down.sql
\i migrations/000022_assignment_identity.down.sql
UPDATE schema_migrations SET version=21 WHERE version=25 AND NOT dirty;
COMMIT;
```

Keep production traffic off the intermediate image. Revert MCP filters and verify pending deliveries. The legacy split actor columns cannot distinguish all admin actions or unknown and system actors. Preserve the snapshot for audit. Rolling back below 20 removes visibility and soft deletion and could republish members. Use an isolated restore with access disabled and reconcile post-backup writes before serving any earlier version. If a migration is dirty, inspect transaction state before changing the recorded version.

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
