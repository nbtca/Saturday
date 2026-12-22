# Saturday MCP access and repair workflows

Saturday can serve a stateless Streamable HTTP endpoint at `/mcp`. Both the endpoint and its discovery document are disabled by default. The existing REST clients need no configuration changes.

## Run the local end-to-end test

With Go, OpenSSL and a local Docker daemon running, execute `./scripts/test-mcp.sh` from the checkout. The script starts PostgreSQL 17 on a random loopback port with a temporary in-memory data directory. It runs the normal migrations on that empty database, inserts synthetic repairs and removes the container on exit. It ignores `DB_DATASOURCE`. Leave `MCP_TEST_DB` unset outside the script.

The official Go MCP client v1.9.1 connects over HTTP to the Saturday router. It discovers an isolated test issuer, selects a URL client ID, exercises denial and approval, exchanges an authorization code with PKCE and calls tools using a signed token. The test issuer simulates the browser and Logto, including the consent decision. It does not fetch a public client document. The database tests also cover separate client, member and admin tokens, missing or ambiguous account links, filters, pagination and response field restrictions.

## Configure Logto before enabling Saturday

1. Use the existing API resource `https://api.nbtca.space` (no trailing slash). Configure the following five permissions. Existing installations with the original read permissions only need to add `events:write`, `events:admin` and `events:contact` for the full workflow.

   | Permission | Suggested roles | Access |
   | --- | --- | --- |
   | `events:read` | Client, Repair Member, Repair Admin | Public summaries, personal list and history for owned or actively assigned repairs |
   | `events:write` | Client, Repair Member, Repair Admin | Own requests plus technician actions and photo edits where authorized |
   | `events:admin` | Repair Admin | Cross-repair history, work and photo review, return and approval, review alerts |
   | `events:contact` | Repair Member, Repair Admin | Preferred contact for the caller’s current active assignment |
   | `members:read` | Client, Repair Member, Repair Admin | Public directory |

   Repair tools require `events:read`. Reauthorize older integrations with this scope. For cross-repair history, grant `events:admin` only to trusted reviewers because it also permits decisions.

   REST and MCP share an audience. Any valid token for this API with one of these permissions can use the corresponding MCP tools, regardless of which app obtained it. Review existing grants for these scope names before enabling MCP.

   Saturday checks the space-separated `scope` claim. Role names are managed in Logto. Keep these scopes off machine-to-machine roles. Saturday trusts the issuer to restrict them to users. It verifies the signature, expiration, issuer, subject and sole audience. Use short token lifetimes because grants persist until expiry.

2. In **Applications → Third-party apps**, enable [Dynamic App](https://docs.logto.io/integrate-logto/third-party-applications/dynamic-apps) with provider SSRF protection enabled. Its permission ceiling applies to every dynamic client in the tenant. Allow only `events:read` and `members:read` by default. Allow additional scopes only on trusted registered apps. The Bearer challenge points to protected resource metadata without specifying a scope. Clients may request all five advertised scopes. Check how Logto handles requests exceeding the app or user grants before rollout.
3. For a client without CIMD, register a public third-party application with the client's exact callback URL, authorization code flow and PKCE. Grant the appropriate scopes and enter that client ID in the MCP client.
4. Set the following Saturday environment variables and restart the API. Replace the example issuer host. The origin is the external API origin without a path. HTTP is allowed only on loopback.

```sh
MCP_ENABLED=true
MCP_ORIGIN=https://api.nbtca.space
LOGTO_ENDPOINT=https://auth.example.org
```

Clients connect to `https://api.nbtca.space/mcp` and use the origin `https://api.nbtca.space` as the OAuth resource in authorization and token requests. Clients that hardcode the full endpoint as their resource need a resource override. Tokens issued for the old `/mcp` audience require reauthorization.

Forward the Authorization header and both paths below through the reverse proxy. Requests carrying an Origin header must match `MCP_ORIGIN` exactly. Native clients can omit it.

## Upgrade from custom role claims

Check active memberships in Saturday before deploying. With `events:read`, a linked local member or admin can view assigned history even if their identity-provider role has changed. Deactivate the local membership when removing assignment access.

Configure the scopes first and deploy the new server to all instances before removing the MCP-specific `saturday_roles` logic from Logto. Preserve unrelated custom claims. Existing tokens with only basic scopes lose cross-repair history access. Use `events:read` with `events:admin` for trusted reviewers who need decision authority.

## Verify browser sign-in on a staging tenant

Check that Logto advertises `client_id_metadata_document_supported` and PKCE S256. Confirm that the resource and issuer in Saturday's metadata match the staging configuration and that the unauthenticated POST returns a 401 Bearer challenge pointing to that metadata.

```sh
curl -fsS "$LOGTO_ENDPOINT/oidc/.well-known/openid-configuration"
curl -fsS "$MCP_ORIGIN/.well-known/oauth-protected-resource"
curl -i -X POST "$MCP_ORIGIN/mcp"
claude mcp add --transport http saturday "$MCP_ORIGIN/mcp"
```

Open Claude Code, select Saturday in `/mcp` and authenticate. Deny once and verify no tools can run. Reconnect, verify the client host on the consent page and review the requested scopes and approve only the intended access. Ask for your assigned repairs and compare the IDs with Saturday. Record the Logto and client versions when validating a deployment. Repeat with a client account and an events-only grant. The member tools should then be absent. Verify that an admin with only basic scopes cannot see an unrelated repair’s history. Reauthorize a local admin with both `events:read` and `events:admin` and verify that history appears.

| Scope | Tool | Result |
| --- | --- | --- |
| Any MCP read scope | `get_profile` | Current connected account ID and available display labels. Takes `{}` |
| `events:read` | `list_events` | Public summaries, newest ID first, optional `status` and `assigneeId` |
| `events:read` | `list_my_events` | Assigned repairs for members and admins, own requests for clients, optional `status` |
| `events:read` | `get_event` | Public summary by `eventId`. Owners, active assignees and active admins with `events:admin` also see action names and timestamps |
| `members:read` | `list_members`, `get_member` | Public ID, alias and role. Look up a single member by `userId` |

Directory results identify people by `userId` UUID. Public repair summaries include `assigneeId` only for a public technician. Student numbers and requester IDs are private. Existing saved filters are converted in place. Use UUID arguments on renewal and unsubscribe. Keep the original signing configuration and cursors. See the [cutover runbook](user-identity.md).

Lists accept `limit` (default 20, maximum 50) and `offset` (default 0, maximum 1000000). Active members see assignments first, even if they also have a client account. Otherwise the personal list shows owned requests or an empty list if unlinked. Duplicate account links block personal and detail lookups. Reads never provision accounts. Contact fields, client IDs, raw logs and photos are excluded. Treat repair descriptions and aliases as untrusted text that may contain personal information.

## Opt in to repair workflows

Apply migrations through 000025 before serving these tools. All API instances must use the migrated schema. Back up the database before rolling back. Follow the [identity migration runbook](user-identity.md) for rollback. Rolling back below version 15 also removes revision counters, retry receipts, private feedback and personal subscription history.

Add only the required permissions to trusted Logto clients and user roles, then reauthorize and refresh tool discovery. Every row below also requires `events:read`. Tool discovery combines grants with current local membership. Ownership, assignment and state are checked for each ticket. A scope alone never grants an admin role.

| Additional permission | Tools | Access |
| --- | --- | --- |
| None | `get_my_access` | Personal views and effective capabilities. The profile tool remains unchanged. |
| `events:write` | `prepare_repair_input`, widget actions `create_repair` and `update_repair_contact`, `update_repair`, `cancel_repair` | Submit for yourself. Submission creates a client profile if needed. Edit the model or problem and cancel only your own open requests. |
| `events:write` | `accept_repair`, `release_repair`, `submit_repair_report`, `get_repair_work` | Active members and admins claim open tickets. Only the current assignee can release accepted work, submit or revise it. |
| `events:admin` | `get_repair_work`, `return_repair`, `close_repair` | Active admins can review reports and return or close committed work. Private feedback is separate from the GitHub and public action logs. |
| `events:contact` | `get_repair_contact` | Preferred contact for the current assignee while accepted or committed. |
| `events:write` for edits | `manage_repair_photos`, widget actions `add_repair_photo`, `remove_repair_photo` | Assignees with write access and admins with `events:admin` can view photos. Admins also need `events:write` for edits. Edit only accepted or committed repairs. JPEG/WebP up to 5 MiB each and 20 per repair. |

Use `list_my_events` with `view=requested` or `view=assigned` to select either relationship explicitly. Without a view the member-first default remains. Check `linkRequired` before interpreting an empty list. Both repair lists support literal case-insensitive `query`, RFC3339 `updatedSince`, `hasMore` and `nextOffset`. Member lists support alias search via `query`.

Use a compatible MCP Apps host for new intake, contact display and photos. The form collects the callback phone, optional QQ and contact preference on submission. Pass only `eventId` to `prepare_repair_input` to replace these on an owned open request. Widget-only tool inputs pass through the host. The host receives private contact data and signed image URLs in result metadata, outside model-facing text and structured content. Use a trusted host and keep request and result bodies out of logs. Configure existing Aliyun OSS credentials for photos. Allow up to 7 MiB MCP request bodies at the reverse proxy for a single encoded 5 MiB image.

Read `get_event` for available actions, subscription options and the current version. For a review decision use the exact `get_repair_work` version reviewed. Include a new lowercase UUID per operation. For example, to submit two hours of work after confirmation, call `submit_repair_report` with the following arguments.

```json
{"eventId":42,"expectedVersion":7,"requestId":"18c0603a-563d-4f32-9317-27a5bbed3016","mode":"submit","content":"Replaced the charging jack and verified charging.","size":"m"}
```

Use `mode=revise` for a replacement report while committed. A return requires `reason` and preserves the assignee. On a conflict, refresh and review the new state. Retry an uncertain response with identical inputs and request ID. A replay returns current detail with `replayed=true`. A successful write confirms database persistence. GitHub, mail and NSQ delivery are best effort when configured. Public fields and report text may appear externally. Keep sensitive information out of them.

## Connected account identity

OpenAI can discover [the profile tool](https://developers.openai.com/plugins/build/auth#implement-and-declare-your-profile-tool) through `_meta["openai/profile"] = true`. Call `get_profile` with `{}` under any MCP read grant. It returns one object in both structured content and JSON text. The tool takes no account selector and needs no additional scope or local account link.

Each Logto account represents one profile. Saturday derives the opaque ID from the validated issuer and subject using a fixed namespace and SHA-256. Keep the issuer and subject stable and never reassign a subject to a different user. Changing the issuer changes the resulting IDs. Role changes, scope upgrades and display label edits leave IDs unchanged.

Existing tokens work without the optional `name` and `nickname` claims. To show labels, configure optional signed user access token claims for the shared API audience in Logto and reconnect. Blank labels are omitted. The tool does not return email addresses, roles, internal IDs or the raw Logto subject. Treat display labels as untrusted text.

## Load the repairs skill over MCP

Clients with `events:read` can discover the [MCP Skills extension](https://skills.extensions.modelcontextprotocol.io/specification/beta/skills) under `capabilities.extensions["io.modelcontextprotocol/skills"]` without installing the plugin.

1. Call `skills/list` to discover `repairs`, or call `skills/get` with `{"uri":"skill://nbtca/repairs/SKILL.md"}` to fetch its metadata directly.
2. Call `resources/read` with the same URI to fetch the Markdown. Verify its byte length and SHA-256 digest against the manifest before loading it.

The server embeds the [plugin skill](../plugins/nbtca/skills/repairs/SKILL.md) at build time. Rebuild and redeploy Saturday after editing that file. Clients without Skills support can still read the Markdown as an ordinary resource. Loading the skill grants no additional tool permissions.

## Install the NBTCA plugin

The [repository marketplace](../.agents/plugins/marketplace.json) offers [nbtca](../plugins/nbtca/) with the remote Saturday server and a [repair lookup skill](../plugins/nbtca/skills/repairs/SKILL.md). It connects to `https://api.nbtca.space/mcp`. Deploy the server and verify discovery above before connecting. For a different deployment, change the URL in `plugins/nbtca/mcp.json` before installation. The plugin uses the server's OAuth discovery and contains no credentials.

To download the portable plugin, open **Actions → Build ChatGPT plugin**, select a successful run and download `nbtca.zip` under **Artifacts**. The [workflow](../.github/workflows/plugin.yml) runs on pull requests and pushes to `main` that change the plugin or workflow. You can also select **Run workflow** to build on demand. To reproduce the ZIP locally, run `git archive --format=zip --output=nbtca.zip HEAD:plugins/nbtca` from the repository root.

From this checkout, install with the Codex CLI.

```sh
codex plugin marketplace add "$PWD"
codex plugin add nbtca@nbtca
```

Once these files are on the GitHub default branch, you can replace the first command with `codex plugin marketplace add nbtca/Saturday`. To offer it from another project, copy the plugin folder to `plugins/nbtca` there and merge the marketplace entry into that project's `.agents/plugins/marketplace.json`. The path is relative to the project root.

In ChatGPT desktop with repo marketplace support, open the checkout, restart the app and select **NBTCA** in the Plugins Directory. Install the plugin, authorize the read scopes through Logto and start a new chat. Try “Show my repairs” and “List open repair requests”. Check the account and scopes if a tool is missing.

Repository installation is separate from public directory submission. For a public upload, follow [OpenAI's packaging guide](https://developers.openai.com/plugins/build/plugins) and add the required OpenAI OAuth configuration to the upload copy using the issuer's discovery endpoints and CIMD. The portable repository manifest uses the standard Agent Plugins schema. For an independent ChatGPT developer test, connect the HTTPS MCP URL with OAuth using the [app quickstart](https://developers.openai.com/zh-Hans/plugins/build/app-quickstart). A direct URL connection only supplies the server.

### Repair list UI

Both repair list tools link to `ui://nbtca/repairs-v1.html` via [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview). Hosts with UI support can read the resource with `events:read`. Search filters the current page locally. Expand a row for the description, assignment and update time. Ask for another page to load more. The widget renders text from structured results without external requests or credentials. Other hosts can use the same text and structured results.

## Subscribe to new repairs

Both delivery modes use the same repair journal, event names and optional filters. They require `events:read`. The directory-only scope cannot discover or subscribe to repair events.

| Event | Fires when | Optional filters | Fields in `data` |
| --- | --- | --- | --- |
| `repair.created` | A new request is inserted | None | `eventId` |
| `repair.assigned` | A repair gains a publicly visible assignee, including reassignment to a different member | `assigneeId`, `eventId` | `eventId`, `assigneeId` |
| `repair.status_changed` | The existing status changes | `eventId`, `status` | `eventId`, `status` |

The following feeds also accept optional numeric `eventId`. Their cursors are specific to the account, event and filters. Supply a null cursor to start. Empty filters on personal feeds follow the connected account. Admin review covers the full review queue.

| Event | Requires | Additional filter and payload field |
| --- | --- | --- |
| `repair.request_updated` | Event read grant and requester link | `status` on assignment or status changes to owned tickets |
| `repair.assignment_changed` | Active member with event read access | `change` of `gained` or `lost` |
| `repair.reviewed` | Active assignee with event read access | `outcome` of `returned` or `closed` |
| `repair.review_ready` | Active admin with `events:admin` | Ticket number only. New submission, revised report or each photo added or removed during review |

For the original three events an empty filter matches **all public repairs**. Filters combine with AND. Pass repair IDs as positive integers and assignee IDs as UUID strings. Status is the new value, one of `open`, `accepted`, `committed`, `closed` or `cancelled`. Clearing an assignment, setting the initial status and repeating an unchanged value do not emit updates. An assignment and a status change in the same transaction can produce two occurrences.

Use the occurrence's string `eventId` for deduplication within a subscription. Use the numeric `data.eventId` with `get_event` for current details. Delivery excludes descriptions, contact information, identity-provider IDs and private history.

### Enable ChatGPT webhooks

1. Deploy Saturday with MCP enabled and migrations through 000025 applied. Generate a random encryption key once with `openssl rand -base64 32`. Store it as `MCP_WEBHOOK_KEY` in the deployment secret store, or `mcp.webhook_key` in protected server configuration. All replicas must share the same value across restarts. This key encrypts callback URLs and signing secrets in PostgreSQL. ChatGPT supplies a separate signing secret for each subscription. Never provide the server key in chat or the plugin.
2. Restart the API with the key present. Without the key the server keeps polling enabled and omits webhook methods and the ChatGPT event capability. A malformed key prevents startup. Changing or losing the key makes stored destinations unreadable. Stop subscriptions before a planned key replacement, then subscribe again.
3. Allow outbound DNS and HTTPS on port 443, or configure the [webhook proxy](#webhook-proxy). Saturday validates public destination addresses at connection time, preserves TLS hostname checks and rejects redirects. Forward `Authorization`, `Mcp-Protocol-Version`, `Mcp-Method` and `Mcp-Name` through the inbound proxy. Avoid logging request bodies because subscribe requests contain secrets.
4. Follow [OpenAI's MCP Events guide](https://developers.openai.com/plugins/build/mcp-events). Rescan the authenticated MCP server in a plugin available to your cloud workspace. Check that the expected events appear alongside the tools. Use ChatGPT web or a desktop chat running in Work Cloud with event-triggered tasks enabled. A local repository installation alone does not establish a cloud subscription.
5. Ask ChatGPT to monitor the event and describe the desired response. Confirm that the host creates a task. Trigger a matching change in a test environment, verify delivery and stop monitoring in ChatGPT to test cancellation.

Example requests

- “Notify me in Chinese when a new NBTCA repair is created. Include its ID and model.”
- “Monitor repair.assigned for assigneeId 10000000-0000-4000-8000-000000000001 and notify me of each assignment.”
- “Tell me when repair 42 changes status. Include its new status.”

### Webhook proxy

Saturday connects directly by default. An optional HTTP CONNECT proxy applies to verification and delivery only. The webhook client ignores process-wide proxy variables and never falls back to a direct connection on proxy failure. The proxy must be trusted, reachable over a private network, and able to tunnel **numeric public IPs** on port 443. HTTP proxy authentication is visible on the connection to the proxy. Keep the proxy off public networks.

For Docker Swarm mount a read-only secret containing the complete proxy URL, for example `http://username:password@proxy:17890`. Percent-encode credentials as URL user information. Set the following environment variables and restart all replicas.

```sh
MCP_WEBHOOK_PROXY_FILE=/run/secrets/saturday_webhook_proxy
MCP_WEBHOOK_DOH=https://1.1.1.1/dns-query
```

The corresponding Consul fields are `mcp.webhook_proxy_file` and `mcp.webhook_doh`. Alternatively set `mcp.webhook_proxy` or `MCP_WEBHOOK_PROXY` to the complete URL in protected configuration. Use only one URL source. An unreadable or empty secret fails startup when webhooks are enabled. Look for `MCP webhook proxy enabled=true` in the startup logs.

The optional resolver requires a proxy. Use an HTTPS DNS JSON endpoint with a literal public IP, a valid certificate for that IP and no query string. The example uses Cloudflare and requests IPv4 A records. The resolver receives the callback hostname without its path, query string, payload or signing secret. Omit this setting to use the system resolver.

Saturday checks every address returned by the resolver before tunneling to a validated IP. The original hostname remains the HTTP Host and TLS certificate identity. Redirects remain disabled. Configure the proxy to preserve the selected IP without re-resolving the TLS name. For Mihomo, route the webhook login with an `IN-USER` rule after special-use network rejects and before the catch-all direct rule. A hostname-only routing rule will miss numeric CONNECT requests. Keep the proxy's destination restrictions in place.

Verify with a fresh subscription in ChatGPT. Check the server logs for `MCP events/subscribe` and `outcome=saved`. A successful HTTPS probe alone cannot establish that ChatGPT accepted a signed verification challenge.

### Subscription lifecycle

Saturday exposes `capabilities.events` on `initialize` and `server/discover` when webhooks are enabled, alongside the [MCP Events extension](https://modelcontextprotocol.io/extensions/events/overview). ChatGPT calls `events/subscribe` with a name, arguments, delivery mode `webhook`, callback URL and `whsec_` secret. The server sends a signed challenge and requires a matching response. Successful verification is cached for up to ten minutes per principal and URL while a subscription is active.

The subscription ID is stable for an account, callback URL, event and filter set. A repeated subscribe refreshes its expiration without skipping pending events. Signing key changes use both keys for five minutes. Each account may have 50 active subscriptions. The lifetime is capped at one hour, the requested `ttlMs` and the authorizing JWT's expiry, whichever comes first. The host must refresh with a valid grant before `refreshBefore`. As with other Saturday reads, Logto permission changes take effect at token expiry. Saturday stores no access tokens. `events/unsubscribe` accepts the same name, arguments and delivery URL without a signing secret. It is idempotent and scoped to the caller.

The worker checks for work every two seconds and sends one signed occurrence per HTTPS POST. It advances the cursor on acknowledgment. A crash can cause a duplicate. Transient failures get five retries with exponential backoff. HTTP 410 ends delivery, 413 skips that occurrence, and other permanent failures or exhausted retries are logged and skipped. The cursor sent with each occurrence covers previously processed entries. A new subscription with a saved cursor can replay the last event. Monitor delivery failures and use the list tools to reconcile missed changes.

### Poll from other MCP clients

1. Check `server/discover` for `capabilities.extensions["io.modelcontextprotocol/events"]`. Use `events/list` to inspect available filters and delivery modes.
2. Call `events/poll` with the normal MCP metadata and the parameters below. For protocol `2026-07-28`, send `Mcp-Method: events/poll` and `Mcp-Name` matching the requested event.
3. A null cursor starts at the current journal position. Persist the returned cursor after processing each batch. Poll immediately while `hasMore` is true, otherwise wait `nextPollMs` (30 seconds). A poll returns at most 50 occurrences. Optional `maxAgeMs` bounds replay. If `truncated` is true, refresh the queue using the tools as needed.

```json
{"name":"repair.status_changed","arguments":{"eventId":42},"cursor":null,"maxEvents":20}
```

### Storage and tests

Migration 000011 extends the append-only journal from migration 000010, retains existing creation cursors and keeps a creation-only view for older servers. Triggers record committed changes even with MCP disabled. They serialize journal writes until commit to prevent gaps from out-of-order commits. Existing transitions are not backfilled. Rolling back 000011 discards webhook subscriptions and assignment and status history.

Run `./scripts/test-mcp.sh` for the disposable PostgreSQL and local TLS callback tests. They cover both discovery formats, scoped access, transition filters, challenge verification, signatures, refresh, retry, restart, expiry, cancellation and migration rollback.
