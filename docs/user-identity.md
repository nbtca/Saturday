# Shared user identity

The public API continues to use student numbers for memberId and numeric IDs for clientId. Existing JWT subjects and the distinction between owning a repair and being assigned to it remain unchanged.

## Phase 1

Create one UUID per account. Link a client to a member only when both have the same unambiguous, nonempty Logto subject. Preserve WeChat-only clients and local members independently. Keep member-specific fields on a profile and associate local roles with the UUID. Keep the single local role expected by the current API.

## Phase 2

Use UUIDs for repair ownership, assignment and attribution. Project legacy identifiers for readers and translate them on writes. Verify the migration on populated PostgreSQL, including a person who both submits and repairs devices, blank identifiers, inactive members and rollback.

Public UUIDs and API field changes are outside this migration.

## Deployment and rollback

The application runs migrations at startup. Stop older writers before upgrading and allow time for exclusive locks and table rewrites. Back up the database first. Deploy migration 11 before 12 if the webhook feature is included. A database already at version 13 will skip a later addition of version 11.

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

Client profiles retain the WeChat identifier, numeric sequence and timestamps. Member profiles retain the student number and all association fields. Keep student numbers stable while older tokens and endpoints use them. An unbound member linking to an existing client adopts its UUID and the member foreign keys follow automatically.

Repair ownership, assignment and closure use UUID foreign keys. Audit records retain the original text for API responses. A historical update that could have been submitted by two distinct people with the same numeric identifier keeps its text with no inferred actor. New actions use the authenticated identity. The optional webhook journal receives a derived student number for assignment notifications.

To roll back, stop writers, run the down migrations in order from 13 through 12, then start the previous application. The rollback restores legacy identifiers and discards internal UUIDs. Running the upgrade again generates new UUIDs.

Run `scripts/test-mcp.sh` to check both a fresh install and a populated upgrade, rollback and re-upgrade with disposable PostgreSQL databases.
