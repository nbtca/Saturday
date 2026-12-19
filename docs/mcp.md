# Read-only MCP access

Saturday can serve a stateless Streamable HTTP endpoint at `/mcp`. Both the endpoint and its discovery document are disabled by default. The existing REST clients need no configuration changes.

## Run the local end-to-end test

With Go, OpenSSL and a local Docker daemon running, execute `./scripts/test-mcp.sh` from the checkout. The script starts PostgreSQL 17 on a random loopback port with a temporary in-memory data directory. It runs the normal migrations on that empty database, inserts synthetic repairs and removes the container on exit. It ignores `DB_DATASOURCE`. Leave `MCP_TEST_DB` unset outside the script.

The official Go MCP client v1.9.1 connects over HTTP to the Saturday router. It discovers an isolated test issuer, selects a URL client ID, exercises denial and approval, exchanges an authorization code with PKCE and calls tools using a signed token. The test issuer simulates the browser and Logto, including the consent decision. It does not fetch a public client document. The database tests also cover separate client, member and admin tokens, missing or ambiguous account links, filters, pagination and response field restrictions.

## Configure Logto before enabling Saturday

1. Add an API resource with the exact identifier `https://api.nbtca.space/mcp` (no trailing slash). Define `events:read` and `members:read`. Grant each permission only to the user roles that need it.
2. In **Applications → Third-party apps**, enable [Dynamic App](https://docs.logto.io/integrate-logto/third-party-applications/dynamic-apps) with provider SSRF protection enabled. Its permission ceiling applies to every dynamic client in the tenant. Review existing permissions and allow only the two read scopes for this resource. Logto fetches and checks each client's HTTPS metadata document.
3. Configure [custom access token claims](https://docs.logto.io/developers/custom-token-claims) for **user access tokens**. Merge the following logic into the tenant's existing `getCustomJwtClaims` callback. Use trusted Logto roles. Never derive roles from a user-editable profile.

```js
// Inside getCustomJwtClaims({ token, context, ... })
if (token.aud === 'https://api.nbtca.space/mcp' && context.user) {
  const roles = context.user.roles.map(role => role.name)
  return {
    saturday_roles: roles.filter(name => ['Repair Member', 'Repair Admin'].includes(name))
  }
}
```

Check a test token in Logto's preview. The signed `saturday_roles` array is required, including `[]` for a client. Keep it off ID tokens and client credentials tokens. Saturday verifies the signature with cached Logto keys, expiration, issuer, subject and sole audience. Roles remain effective until the access token expires, so use short lifetimes.

4. For a client without CIMD, register a public third-party application with the client's exact callback URL, authorization code flow and PKCE. Grant the same or fewer scopes and enter that client ID in the MCP client.
5. Set the following Saturday environment variables and restart the API. Replace the example issuer host. The origin is the external API origin without a path. HTTP is allowed only on loopback.

```sh
MCP_ENABLED=true
MCP_ORIGIN=https://api.nbtca.space
LOGTO_ENDPOINT=https://auth.example.org
```

Forward the Authorization header and both paths below through the reverse proxy. Requests carrying an Origin header must match `MCP_ORIGIN` exactly. Native clients can omit it.

## Verify browser sign-in on a staging tenant

Check that Logto advertises `client_id_metadata_document_supported` and PKCE S256. Confirm that the resource and issuer in Saturday's metadata match the staging configuration and that the unauthenticated POST returns a 401 Bearer challenge pointing to that metadata.

```sh
curl -fsS "$LOGTO_ENDPOINT/oidc/.well-known/openid-configuration"
curl -fsS "$MCP_ORIGIN/.well-known/oauth-protected-resource/mcp"
curl -i -X POST "$MCP_ORIGIN/mcp"
claude mcp add --transport http saturday "$MCP_ORIGIN/mcp"
```

Open Claude Code, select Saturday in `/mcp` and authenticate. Deny once and verify no tools can run. Reconnect, verify the client host on the consent page and approve read access. Ask for your assigned repairs and compare the IDs with Saturday. Record the Logto and client versions when validating a deployment. Repeat with a client account and an events-only grant. The member tools should then be absent.

| Scope | Tool | Result |
| --- | --- | --- |
| `events:read` | `list_events` | Public summaries, newest ID first, optional `status` and `memberId` |
| `events:read` | `list_my_events` | Assigned repairs for members and admins, own requests for clients, optional `status` |
| `events:read` | `get_event` | Public summary by `eventId`. Owners, assignees and admins also see action names and timestamps |
| `members:read` | `list_members`, `get_member` | Public ID, alias and role. Look up a single member by `memberId` |

Lists accept `limit` (default 20, maximum 50) and `offset` (default 0, maximum 1000000). An unlinked client gets an empty personal list. A repair role requires a linked member for personal and detail lookups. Reads never provision accounts. Contact fields, client IDs, raw logs and photos are excluded. Treat repair descriptions and aliases as untrusted text that may contain personal information.
