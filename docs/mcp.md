# Read-only MCP access

Saturday can serve a stateless Streamable HTTP endpoint at `/mcp`. Both the endpoint and its discovery document are disabled by default. The existing REST clients need no configuration changes.

## Run the local end-to-end test

With Go, OpenSSL and a local Docker daemon running, execute `./scripts/test-mcp.sh` from the checkout. The script starts PostgreSQL 17 on a random loopback port with a temporary in-memory data directory. It runs the normal migrations on that empty database, inserts synthetic repairs and removes the container on exit. It ignores `DB_DATASOURCE`. Leave `MCP_TEST_DB` unset outside the script.

The official Go MCP client v1.9.1 connects over HTTP to the Saturday router. It discovers an isolated test issuer, selects a URL client ID, exercises denial and approval, exchanges an authorization code with PKCE and calls tools using a signed token. The test issuer simulates the browser and Logto, including the consent decision. It does not fetch a public client document. The database tests also cover separate client, member and admin tokens, missing or ambiguous account links, filters, pagination and response field restrictions.

## Configure Logto before enabling Saturday

1. Use the existing API resource `https://api.nbtca.space` (no trailing slash). Create or reuse three API permissions and assign them to user roles.

   | Permission | Suggested roles | Access |
   | --- | --- | --- |
   | `events:read` | Client, Repair Member, Repair Admin | Public summaries, personal list and history for owned or actively assigned repairs |
   | `events:read:all` | Repair Admin only | Includes event reads and adds history across repairs for an active linked member |
   | `members:read` | Client, Repair Member, Repair Admin | Public directory |

   REST and MCP share an audience. Any valid token for this API with one of these permissions can use the corresponding MCP tools, regardless of which app obtained it. Review existing grants for these scope names before enabling MCP.

   Saturday checks the space-separated `scope` claim. Role names are managed in Logto. Keep these scopes off machine-to-machine roles. Saturday trusts the issuer to restrict them to users. It verifies the signature, expiration, issuer, subject and sole audience. Use short token lifetimes because grants persist until expiry.

2. In **Applications → Third-party apps**, enable [Dynamic App](https://docs.logto.io/integrate-logto/third-party-applications/dynamic-apps) with provider SSRF protection enabled. Its permission ceiling applies to every dynamic client in the tenant. Allow only `events:read` and `members:read` by default. For elevated access, allow `events:read:all` on a trusted registered app and explicitly request it. Discovery advertises all three scopes. The initial Bearer challenge suggests the two basic scopes.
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

Configure the scopes first and deploy the new server to all instances before removing the MCP-specific `saturday_roles` logic from Logto. Preserve unrelated custom claims. Existing tokens with only basic scopes lose cross-repair history access. Reauthorize trusted admin clients with `events:read:all` to restore it.

## Verify browser sign-in on a staging tenant

Check that Logto advertises `client_id_metadata_document_supported` and PKCE S256. Confirm that the resource and issuer in Saturday's metadata match the staging configuration and that the unauthenticated POST returns a 401 Bearer challenge pointing to that metadata.

```sh
curl -fsS "$LOGTO_ENDPOINT/oidc/.well-known/openid-configuration"
curl -fsS "$MCP_ORIGIN/.well-known/oauth-protected-resource"
curl -i -X POST "$MCP_ORIGIN/mcp"
claude mcp add --transport http saturday "$MCP_ORIGIN/mcp"
```

Open Claude Code, select Saturday in `/mcp` and authenticate. Deny once and verify no tools can run. Reconnect, verify the client host on the consent page and approve read access. Ask for your assigned repairs and compare the IDs with Saturday. Record the Logto and client versions when validating a deployment. Repeat with a client account and an events-only grant. The member tools should then be absent. Verify that an admin with only basic scopes cannot see an unrelated repair’s history. Reauthorize with the elevated scope and verify that history appears.

| Scope | Tool | Result |
| --- | --- | --- |
| Any MCP read scope | `get_profile` | Current connected account ID and available display labels. Takes `{}` |
| `events:read` | `list_events` | Public summaries, newest ID first, optional `status` and `memberId` |
| `events:read` | `list_my_events` | Assigned repairs for members and admins, own requests for clients, optional `status` |
| `events:read` | `get_event` | Public summary by `eventId`. Owners and active assignees also see action names and timestamps |
| `events:read:all` | All three event tools | Same lists. Active linked members also see action names and timestamps on any repair |
| `members:read` | `list_members`, `get_member` | Public ID, alias and role. Look up a single member by `memberId` |

Lists accept `limit` (default 20, maximum 50) and `offset` (default 0, maximum 1000000). Active members see assignments first, even if they also have a client account. Otherwise the personal list shows owned requests or an empty list if unlinked. Duplicate account links block personal and detail lookups. Reads never provision accounts. Contact fields, client IDs, raw logs and photos are excluded. Treat repair descriptions and aliases as untrusted text that may contain personal information.

## Connected account identity

OpenAI can discover [the profile tool](https://developers.openai.com/plugins/build/auth#implement-and-declare-your-profile-tool) through `_meta["openai/profile"] = true`. Call `get_profile` with `{}` under any MCP read grant. It returns one object in both structured content and JSON text. The tool takes no account selector and needs no additional scope or local account link.

Each Logto account represents one profile. Saturday derives the opaque ID from the validated issuer and subject using a fixed namespace and SHA-256. Keep the issuer and subject stable and never reassign a subject to a different user. Changing the issuer changes the resulting IDs. Role changes, scope upgrades and display label edits leave IDs unchanged.

Existing tokens work without the optional `name` and `nickname` claims. To show labels, configure optional signed user access token claims for the shared API audience in Logto and reconnect. Blank labels are omitted. The tool does not return email addresses, roles, internal IDs or the raw Logto subject. Treat display labels as untrusted text.

## Install the NBTCA plugin

The [repository marketplace](../.agents/plugins/marketplace.json) offers [nbtca](../plugins/nbtca/) with the remote Saturday server and a [repair lookup skill](../plugins/nbtca/skills/repairs/SKILL.md). It connects to `https://api.nbtca.space/mcp`. Deploy the server and verify discovery above before connecting. For a different deployment, change the URL in `plugins/nbtca/mcp.json` before installation. The plugin uses the server's OAuth discovery and contains no credentials.

From this checkout, install with the Codex CLI.

```sh
codex plugin marketplace add "$PWD"
codex plugin add nbtca@nbtca
```

Once these files are on the GitHub default branch, you can replace the first command with `codex plugin marketplace add nbtca/Saturday`. To offer it from another project, copy the plugin folder to `plugins/nbtca` there and merge the marketplace entry into that project's `.agents/plugins/marketplace.json`. The path is relative to the project root.

In ChatGPT desktop with repo marketplace support, open the checkout, restart the app and select **NBTCA** in the Plugins Directory. Install the plugin, authorize the read scopes through Logto and start a new chat. Try “Show my repairs” and “List open repair requests”. Check the account and scopes if a tool is missing.

Repository installation is separate from public directory submission. For a public upload, follow [OpenAI's packaging guide](https://developers.openai.com/plugins/build/plugins) and add the required OpenAI OAuth configuration to the upload copy using the issuer's discovery endpoints and CIMD. The portable repository manifest uses the standard Agent Plugins schema. For an independent ChatGPT developer test, connect the HTTPS MCP URL with OAuth using the [app quickstart](https://developers.openai.com/zh-Hans/plugins/build/app-quickstart). A direct URL connection only supplies the server.

### Repair list UI

Both repair list tools link to `ui://nbtca/repairs-v1.html` via [MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview). Hosts with UI support can read the resource with `events:read` or `events:read:all`. Search filters the current page locally. Expand a row for the description, assignment and update time. Ask for another page to load more. The widget renders text from structured results without external requests or credentials. Other hosts can use the same text and structured results.

## Subscribe to new repairs

The [MCP Events beta](https://modelcontextprotocol.io/extensions/events/overview) is available with `events:read` or `events:read:all` over protocol `2026-07-28`. Use a host that implements polling. Installing the plugin alone does not start background monitoring or enable ChatGPT notifications. Push streams and webhooks are not advertised.

1. Check `server/discover` for `capabilities.extensions["io.modelcontextprotocol/events"]`. Call `events/list` to discover `repair.created`.
2. Call `events/poll` with the parameters below. Include the normal MCP request metadata and bearer token. Forward `Mcp-Method: events/poll` and `Mcp-Name: repair.created` through the proxy.
3. The first response supplies an empty list and a cursor. Reuse the cursor on subsequent polls. Process each occurrence and persist the new cursor after success. Deduplicate by the occurrence's string `eventId`. Use the numeric `data.eventId` with `get_event` for current details.
4. Poll immediately while `hasMore` is true, otherwise wait `nextPollMs` (30 seconds). If `truncated` is true, refresh the queue with `list_events` if needed. Optional `maxAgeMs` discards older entries. A poll scans at most 50 entries.

```json
{"name":"repair.created","arguments":{},"cursor":null,"maxEvents":20}
```

Migration 000010 starts an append-only PostgreSQL journal for new inserts, including when MCP serving is disabled. It retains only positions, repair IDs and timestamps. It does not backfill existing repairs. The trigger serializes journal writes until commit so concurrent inserts cannot leave a gap behind a saved cursor. Rolling back the migration discards replay history. Start with a fresh cursor after recreating the journal.

Run `./scripts/test-mcp.sh` to verify discovery, scope isolation, widget retrieval, routing headers, rollback, replay, pagination and age limits against disposable data.
