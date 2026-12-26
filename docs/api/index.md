---
layout: default
title: API
nav_order: 2
has_children: true
---

# API 文档

## REST versions

| Version | Interactive documentation | OpenAPI | Intended use |
| --- | --- | --- | --- |
| V2 | [Stable](https://api.nbtca.space/v2/docs) | [JSON](https://api.nbtca.space/v2/openapi.json) · [YAML](https://api.nbtca.space/v2/openapi.yaml) | Existing iOS and Android clients |
| V3 | [Preview](https://api.nbtca.space/v3/docs) | [JSON](https://api.nbtca.space/v3/openapi.json) · [YAML](https://api.nbtca.space/v3/openapi.yaml) | Home and new integrations |

V3 uses userId, bio, assigneeId and availableActions. Contact is fetched separately via GET /events/{EventId}/contact. V2 retains the legacy member, profile and inline contact fields for authorized clients. See [field visibility](../field-visibility.md). Each version has its own Huma instance and schema registry. Generate clients from the matching specification. The server URL includes the version, so use relative operations such as `/events` without repeating the prefix.

Local references are available at [V2](http://localhost:4000/v2/docs) and [V3](http://localhost:4000/v3/docs). Unprefixed REST requests, including `/docs` and `/openapi.json`, continue to serve V2 without redirects. MCP and webhooks remain at their existing root paths.

## Deployment order

1. Deploy the application first. Traefik can keep stripping `/v2` and the legacy repair host can keep stripping `/api`. Forward `/v3` unchanged.
2. Check both versions of `/ping`, `/docs` and `/openapi.json` through the proxy. Verify the version and server URL in each document.
3. Deploy Home only after verifying that V3 includes /me and the contact operation. The initial versioning release does not include these operations.
4. Once all replicas support both prefixes, Traefik can pass `/v2` through unchanged. Keep any existing rewrites for non-REST callers until their URLs have been checked. Restore prefix stripping before rolling back to an older application.

Register common endpoints in `registerShared`. When an operation changes, register the original in `registerV2` and its replacement in `registerV3`. Preserve the V2 request and response types for installed clients. Run `go test ./...` and `scripts/test-mcp.sh` with Docker available to verify the versioned and legacy routes.
