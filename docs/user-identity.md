# Shared user identity

The public API continues to use student numbers for memberId and numeric IDs for clientId. Existing JWT subjects and the distinction between owning a repair and being assigned to it remain unchanged.

## Phase 1

Create one UUID per account. Link a client to a member only when both have the same unambiguous, nonempty Logto subject. Preserve WeChat-only clients and local members independently. Keep member-specific fields on a profile and associate local roles with the UUID. Keep the single local role expected by the current API.

## Phase 2

Use UUIDs for repair ownership, assignment and attribution. Project legacy identifiers for readers and translate them on writes. Verify the migration on populated PostgreSQL, including a person who both submits and repairs devices, blank identifiers, inactive members and rollback.

Public UUIDs and API field changes are outside this migration.
