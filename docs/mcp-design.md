# Saturday MCP · From repair request to closure

**Design and rollout plan.** The [deployed interface guide](mcp.md) describes what works today. The first release lets a requester, technician and reviewer finish one repair together, including a return for corrections. Keep the six existing tool names and three event names. Add small, purpose-specific actions and let the server tell the assistant which are available now.

### Implementation notes

See [current contracts and permissions](mcp.md#opt-in-to-repair-workflows) for implemented behavior. The repair loop combines submission and revision into `submit_repair_report(mode)`. Contact entry and photo uploads use MCP Apps with direct widget calls. Text-only hosts can inspect and change tickets but need a compatible host for these forms. The wire format uses action names and integer versions. Integrations run after commit with best-effort delivery. Durable integration jobs, standalone web forms and the later operations under “Beyond the repair loop” remain proposals.

## One repair, three people

| Person and request | What the assistant does | What the person sees |
| --- | --- | --- |
| Requester · “My ThinkPad won’t charge. Can you file a repair?” | Collect the missing phone privately, show the public description and masked contact, confirm and call `create_repair`. | “Filed #42. It’s open. You can edit or cancel until someone takes it.” Offer updates for #42. |
| Technician · “What can I take today?” | `list_events(status=open)`, then `get_event` for the selected number. On “I’ll take #42”, call `accept_repair`. | “You’re assigned to #42.” Offer the preferred contact method, photo upload or release. |
| Technician · “Replaced the jack and tested charging. Two hours.” | Preview the report, map two hours to `m`, then `submit_repair_report`. | “#42 is waiting for review.” Allow corrections until a decision. |
| Reviewer · “Anything waiting for approval?” | `list_events(status=committed)`, then `get_repair_work` for the latest report, effort, photos and review history. | “#42 · Replaced jack · 2 h · 2 photos.” Offer to close or return with feedback. |
| Reviewer · “Send it back for a battery test.” | `return_repair` with feedback. The assignee gets a review notification and retrieves the reason privately. | “#42 is back with the same technician.” |
| Technician and reviewer | Technician resubmits after testing. Reviewer checks the new revision and calls `close_repair`. | Requester gets a closure alert. Technician sees completed work. Reviewer can include #42 in a report. |

Other endings matter. An open request can be cancelled. A technician can release an accepted repair, which clears the assignee and puts it back in the open queue. A returned report stays assigned. A submitted report can be revised without changing status.

## What exists and what is missing

- [MCP tools](../internal/mcpserver/tools.go) and [profile](../internal/mcpserver/profile.go) expose public repair and member summaries, limited history and an opaque account profile. The [list widget](../internal/mcpserver/repairs.html) searches only the loaded page. A dual-role account sees assignments first and cannot explicitly list its own requests.
- [Routes](../router/main.go) and the [action rules](../util/event-action.go) already cover most repair writes. Use those rules over older planning examples. Acceptance assigns the caller. There is no general dispatch-to-another-member action. Only a committed repair can be closed. Reject currently records no feedback.
- [Event delivery](../internal/mcpserver/events.go) supports polling and optional signed webhooks. Creation, assignment and status changes cover many alerts. They miss a revised submission, clearing an assignee and photo changes. A destination of `accepted` alone cannot distinguish a claim from a return.
- [Account links](user-identity.md) support both relationships. [Ticket identity](event-identity.md) uses numeric `eventId` in MCP. Keep member IDs as strings with leading zeros. Never ask users for database UUIDs, Logto subjects or their own member number to monitor themselves.

## Make discovery useful

1. Keep `get_profile` unchanged. Add `get_my_access({})` for questions like “Why can’t I take this?” Return available views, enabled capabilities and a concrete next step for missing links, inactive membership or missing grants. No setup call required for routine use.
2. Extend `list_my_events` with optional `view: requested | assigned`. Preserve today's default when omitted. “我的报修” means requested, “我接的单” means assigned. For ambiguous “my repairs” on dual accounts, show both labeled groups. Never fall back to the public list. Distinguish an empty queue from an unlinked account.
3. Add optional server-side `query` for model/problem and `updatedSince` to both lists. Add `hasMore` and `nextOffset`, keep existing limits. Support alias search on `list_members`. Clarify duplicate matches. Show #number, model, short issue, assignee and plain-language status. Keep raw status in structured output.
4. Extend `get_event` with `version`, `availableActions` and relevant `watchOptions`. Derive actions from grants, current links, ownership, assignment and state. Include tool names and required business fields. Return the same refreshed detail after a successful repair write. The widget and text clients share these results. A button starts a review of the proposed action.
5. Use plain language in the user's language. Map open → available, accepted → in progress, committed → awaiting review, closed → completed, cancelled → cancelled. “Finish my work” submits a report for a technician. “Approve” closes it for a reviewer. Clarify if a dual-role user's intent is unclear.

## Repair tool contracts

Every existing-ticket tool takes `eventId`. Additional fields below exclude concurrency and retry metadata. A question mark indicates optional input. Require `events:read` alongside these grants. Legacy `events:read:all` continues to satisfy the read requirement.

| Tool | Additional inputs | Eligible caller and effect |
| --- | --- | --- |
| `create_repair` | problem, contactRef, model? | `events:write` · create for the signed-in requester → open |
| `update_repair` | problem?, model?, contactRef? | Same grant and owner · patch at least one field while open |
| `cancel_repair` | — | Same grant and owner · open → cancelled |
| `accept_repair` | — | `events:write` · active technician or admin takes open → accepted |
| `release_repair` | — | Same grant and current assignee · accepted → open |
| `get_repair_contact` | — | `events:contact` · active assignee while accepted or committed, preferred channel only on explicit request |
| `get_repair_work` | — | `events:write` + active assignee or `events:admin` + active admin · latest submission, size, revision history, feedback, photo metadata and current version |
| `add_repair_photos`, `remove_repair_photo` | uploadRefs[] or photoId | `events:write` · active assignee or active admin with `events:admin`, accepted or committed only |
| `submit_repair_report` | content, size? | `events:write` and assignee · accepted → committed, including resubmission |
| `revise_repair_report` | content, size? | `events:write` and assignee · committed → committed, new revision |
| `return_repair` | reason | `events:admin` and active admin · committed → accepted, preserve assignee |
| `close_repair` | — | `events:admin` and active admin · committed → closed |

**Contact and photos.** The [request inputs](../router/input_types.go) require phone and problem. Offer a secure MCP App form or short-lived authenticated Saturday page for phone, optional QQ and preference. A proposed `prepare_repair_input(kind, eventId?)` opens contact or photo entry and returns an opaque handle. Bind it to the caller, purpose and ticket or new draft. On submit, exchange the completed handle server-side, consume once on success and never echo secrets. Allow a text host to resume the same draft after entry. Show contact or private photos in an authenticated view, never in list rows or alert payloads. Use the existing photo validations including 5 MiB per file and 20 per repair. No arbitrary URL imports.

**Report and feedback.** Map xs/s/m/l/xl to 0.5/1/2/4/8 hours. Leave omitted effort unchanged and ask before rounding. Save return reasons in a new restricted review record linked to the action log. Show them to the assignee and reviewers. Keep them out of GitHub, public history and email bodies. Review the exact revision, including its photos, before closing.

### Example interaction

After “Take #42”, a host reads `get_event({"eventId":42})` and sees the following excerpt.

```json
{
  "event": {"eventId":42,"model":"ThinkPad","status":"open"},
  "version":"v7",
  "availableActions":[{"tool":"accept_repair","label":"Take this repair"}],
  "watchOptions":[{"name":"repair.status_changed","arguments":{"eventId":42}}]
}
```

The host calls `accept_repair({"eventId":42,"expectedVersion":"v7","requestId":"a1e209e8-20be-4c83-82fc-d989d61ffaba"})`. If someone else got there first, return a tool error with structured recovery information.

```json
{
  "code":"state_conflict",
  "message":"#42 has already been taken. You can choose another open repair.",
  "next":{"tool":"list_events","arguments":{"status":"open"}}
}
```

Never automatically take the next repair. Other actionable errors include `contact_required`, `link_required`, `scope_required`, `invalid_size` and `stale_review`. Use a uniform unavailable response for hidden or inaccessible private records.

## What users can subscribe to

Subscribe to outcomes through the existing events extension. Avoid separate watch/unwatch tools or a subscription for every tool call. Offer one-click presets from results and let the host manage cancellation. Keep polling and webhook discovery consistent.

| User intent | Event and arguments | Access and availability |
| --- | --- | --- |
| “Follow #42” | `repair.status_changed {eventId:42}`, optionally `repair.assigned {eventId:42}` | Today · any event reader, public facts only |
| “Tell me when #42 closes” | `repair.status_changed {eventId:42,status:"closed"}` | Today · any event reader |
| “Show every new request” | `repair.created {}` | Today · any event reader, explicit queue-wide opt-in |
| “Tell me when a repair goes back into the queue” | `repair.status_changed {status:"open"}` | Today · any event reader, excludes initial creation |
| “Who took a repair?” | `repair.assigned {memberId:"0012345678"}` or filter by ticket | Today · any event reader, includes reassignment |
| “When should I review?” | `repair.status_changed {status:"committed"}` | Today · public transition, misses revisions |
| “Follow all my requests” | `repair.request_updated {}` | New · event reader with requester link, own tickets only, assignment, release and status changes |
| “Tell me when my workload changes” | `repair.assignment_changed {change?}` | New · active worker, self only, gained or lost including release and reassignment |
| “Tell me when my report comes back or passes” | `repair.reviewed {outcome?}` | New · active assignee, returned or closed, fetch feedback separately |
| “Keep my review inbox current” | `repair.review_ready {eventId?}` | New · active reviewer, submitted, resubmitted, revised or evidence changed while committed |
| “Notify me when an invite is accepted” | `member.invitation_accepted {}` | Later · inviting admin with member management grant, no email or invitation token |

**Default choices.** Suggest the personal preset after filing or claiming, and the review inbox for admins. Start only on request. Empty arguments on existing public events match everyone. Empty arguments on the new personal events always resolve from the authenticated principal. Reject unsupported filters. Never widen a failed personal subscription. Do not subscribe to profile reads, searches, exports, contact access or individual photo uploads by default. Add time-based reminders via a scheduled queue query, since inactivity produces no transition.

**Delivery rules.** Record the domain action and before/after relationships transactionally for all writers, including REST and GitHub-driven actions. Use one occurrence per logical action per new feed. Keep existing public occurrences unchanged. Derive recipients from immutable internal IDs at occurrence time. For a loss of assignment, notify only the former worker with ticket number and loss marker, with no continuing work access. Recheck active membership, required relationship, deletion and grant expiry at discovery where applicable, subscription, refresh, poll, replay and webhook dispatch. Bind private cursors and stored subscriptions to principal, event and filters. Store no bearer tokens.

Send only `data.eventId`, change or outcome, and a revision identifier when needed. Deduplicate retries by subscription and occurrence ID. Coalesce overlapping presets by ticket and revision. Re-fetch current authorized detail before suggesting action. Never act on notification text. On truncation or expired delivery, reconcile using the corresponding queue. Report monitoring as active only after host confirmation. Keep Saturday notification preferences independent from MCP subscriptions.

## Beyond the repair loop

| Story | Proposed tools and boundaries |
| --- | --- |
| Member maintains their account | `get_my_member_profile`, `update_my_member_profile` for self-only fields and avatar, `get_notification_preferences`, `update_notification_preferences` for the existing three toggles. Separate self-service grants. |
| Admin onboards a volunteer | `invite_member(email)` with recipient confirmation, `list_member_invitations` for follow-up. Reuse [verified email acceptance](../router/provision.go) in a secure page, then reconnect and check `get_my_access`. Never put invitation tokens, passwords or account binding operations in chat. |
| Admin manages the roster | `search_team_members`, `update_team_member` for authorized name and section corrections with a field diff. Keep bulk imports, role elevation and identity recovery in dedicated administration until separately designed. |
| Admin reports service hours | `summarize_repairs` for counts and hours by period, status and member. `export_repairs` for a confirmed, filtered, expiring authenticated XLSX download. Separate reporting and personal-data export grants. |
| Admin removes spam or reverses a mistake | `hide_repair`, `list_hidden_repairs`, `restore_repair` under a moderation grant with reason and audit. Preserve state and warn that external copies remain. Hidden listing needs a new query. |

## Implementation and release checks

1. **Read improvements.** Extend [discovery](../internal/mcpserver/server.go), projections, widget and [plugin instructions](../plugins/nbtca/skills/repairs/SKILL.md) together. Filter tools by grants and verify access again in handlers. Keep existing read clients working. Add no writes to default OAuth grants. Use separate write tool annotations, flag destructive actions and external effects accurately.
2. **One complete repair loop.** Ship the repair table, secure forms, private feedback and personal feeds together behind opt-in grants. Resolve the actor from the verified subject. Reads never create links. For first-time filing, preview creation of a client profile and create it only on confirmed submission, reusing an unambiguous existing account. Fail closed on ambiguous links. Check active local admin status for review. Existing `events:read:all` alone conveys no write authority.
3. **Safe writes.** Share a service command path across transports. [UpdateEvent](../repo/event.go) already checks prior status, which cannot detect two revisions in the same status. Increment a ticket version for edits, actions, visibility and photo changes across writers. Lock and validate under the transaction. Require `expectedVersion` on existing-ticket writes. Store a caller/tool/requestId receipt and input digest atomically with the mutation, audit and journal. Replay identical retries without repeating effects, reject changed input and recheck access before returning any detail.
4. **External effects.** [EventService.Act](../service/event.go) attempts GitHub sync and notifications after saving. Show a concise preview of public fields, recipients and consequences before confirmation. Audit GitHub rendering, including actor email and report text, before enabling writes. Use durable, deduplicated delivery jobs and distinguish saved changes from pending or failed sync. Treat all returned text as untrusted. Require explicit user intent for each mutation, especially cancellation, removal, closure, invitations, export and moderation.
5. **Operational tools.** Add account, roster, reporting and moderation tools after the repair loop. Keep assignment to another technician, reopening closed tickets and automated approval outside this proposal.

Extend [MCP end-to-end tests](../mcp_e2e_test.go) and [event tests](../mcp_extensions_test.go) with a full three-account journey, a dual account, first-time filing, cancel and release paths, two simultaneous claims, stale approval after report or photo edits, retry after timeout, private field redaction and a revoked worker during replay. Verify both webhook and polling behavior, no alert on rollback, no hidden repair leakage, no duplicate review alert per action and unchanged legacy filters. Run `./scripts/test-mcp.sh` against disposable PostgreSQL before release.
