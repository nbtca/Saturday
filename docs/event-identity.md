# Event identity and deletion

Migration 14 keeps the existing auto-incrementing ticket number as `event.number` and assigns a UUID primary key to every repair. HTTP responses include `id`, `number`, and the legacy numeric alias `eventId`. HTTP event paths accept either the UUID or the number. MCP tools, subscription filters, webhook payloads and GitHub references continue to use ticket numbers.

| Admin operation | HTTP request |
| --- | --- |
| Hide a repair | `DELETE /admin/events/{EventId}` |
| Restore a repair | `POST /admin/events/{EventId}/restore` |

Both operations retain the status, photos and history. They append a log entry with the administrator's identity. Use `event_view` for reports that exclude deleted repairs. Administrators with database access can find deleted numbers with the following query.

```sql
SELECT number, id, status, deleted_at
FROM event
WHERE deleted_at IS NOT NULL
ORDER BY deleted_at DESC;
```

Deletion hides the repair from future feed queries while it is deleted. It cannot retract notifications or external GitHub issues. Restoring a ticket makes historical entries eligible for replay again.

## Deployment

The application runs migrations at startup. Back up the database and stop old writers before starting the new version. The migration takes exclusive locks and rewrites event references. Avoid running old and new versions concurrently.

Check legacy data before upgrading.

```sql
-- These photos require an existing parent before the UUID foreign key can be added.
SELECT p.photo_id, p.event_id FROM event_photo p
LEFT JOIN event e USING (event_id) WHERE e.event_id IS NULL;

-- Repairs without a recorded status retain their blank status.
SELECT e.event_id FROM event e
LEFT JOIN event_event_status_relation r USING (event_id) WHERE r.event_id IS NULL;
```

Existing logs with missing actions retain a null action. New entries require an action. Historical actor and transition fields stay null when the original data lacks them.

Downgrading requires restoring soft-deleted tickets first. The down migration discards UUIDs and the new transition fields. Reapplying the migration generates new UUIDs. The pre-upgrade backup has no UUIDs. Take a separate version 14 snapshot before downgrading if you need to recover those identifiers.

The deployment workflow runs on pushes to `main`. Use a stop-first update. After startup, confirm that `schema_migrations` contains version 14 with `dirty = false`, then check the same ticket by both number and UUID. If rollback is necessary, pause writes and use the version 14 migration files to step down once before restarting the version 13 server. Reverting only the application image leaves the old binary incompatible with the database. A full restore from the pre-upgrade dump would lose later writes.

Run `sh scripts/test-mcp.sh` to exercise the migration and event behavior on a disposable PostgreSQL 17 database.
