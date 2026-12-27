# Field visibility

## V3 and MCP

A UUID identifies a user. It grants no permissions. A requester can also volunteer, but the requester ID is never part of a repair response.

| Surface | Visible fields and restrictions |
| --- | --- |
| User | Only the authenticated user can read or change their own alias, avatar and bio at `/me`. Directory publication is controlled separately. |
| Directory | Active, undeleted profiles expose userId, alias, avatar, bio, role and joinYear. Public profiles are visible to everyone, members profiles to active members and admins, and private profiles to self and admins. Search, direct lookup and pagination enforce this before returning results. |
| Membership | The authenticated member and REST admins can see studentId, name, section, phone, QQ and notification preferences. A student number is a registration attribute. Logto, GitHub and WeChat identifiers are server-side. |
| Repair summaries | Model and problem are public user input. Never enter private data there. The public timeline contains actions and timestamps without notes or actors. Only publicly listed assignees and closers are embedded. A hidden assignee can still work via isAssignee and availableActions. |
| Private repair | The owner, current active assignee and authorized admin can see the detailed history and evidence. Actor and uploader UUIDs stay internal. Lists and mutations also omit contact fields. |
| REST contact | GET /events/{EventId}/contact returns just the preferred channel and value to the owner or the active assignee while accepted or committed. Review privileges alone give no access. |
| MCP | Member tools require members:read. Repair summaries and public assignment subscriptions omit private identities. Private delivery checks the recipient's account link and current access. The contact tool requires events:contact and current assignment. Only widget metadata carries the preferred value, which the host can still read. |
| Outbound | Email links to Home. NSQ receives the ticket number, action and timestamp. Automated GitHub content excludes user input and identity. Admin workbooks use UUIDs, ticket activity and hours without contact fields, class or free text. |

A public assignment occurrence is suppressed entirely if the assignee is no longer public at read time. This prevents a filter from revealing a hidden assignment. Personal feeds remain independent. Remove any embedded student number from legacy alias, avatar or bio via PATCH /me before publishing a private profile. Changing visibility cannot retract prior delivery, manually written GitHub comments or copies of exports.

Soft deletion retains roles and preferences for restoration. It hides the membership, denies technician access and leaves requester history intact. An admin must release or complete active work before removal and cannot remove themselves. Restoring the membership restores the saved visibility. Deleted membership is distinct from deleting a repair.

See the [deployment runbook](user-identity.md), [REST projections](../model/event.go), [authorization rules](../service/event_access.go) and [feed queries](../repo/repair_journal.go).

## V2 compatibility

Both the unprefixed and /v2 routes use the same legacy types. V2 retains the ten-digit student number as memberId for existing clients. This exposes the student number of every public member in the directory and on associated tickets, including through unprefixed routes. Visibility still applies. V3 and MCP use UUIDs for these public identities. Profile maps to bio. Private member and token responses retain legacy provider fields.

Public repairs omit contact fields and use zero for clientId. Private responses return the numeric clientId only to the owner. The owner and the current technician on accepted or committed work receive inline contact fields. Review privileges alone do not grant contact access. V2 may include the visible assignee and closer IDs in private history and photo metadata.
