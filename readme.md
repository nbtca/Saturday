# Saturday

A restful API for nbtca repair service.

Related projects:

- [Sunday](https://github.com/nbtca/Sunday) (Web frontend)
- [Hawaii](https://github.com/nbtca/Hawaii) (WeChat mini program)

## MCP server

See [MCP access and repair workflows](docs/mcp.md) for Logto setup, the [NBTCA plugin for ChatGPT desktop and Codex](docs/mcp.md#install-the-nbtca-plugin), the repair list UI, [repair webhooks and polling](docs/mcp.md#subscribe-to-new-repairs) and the disposable PostgreSQL test.

## Configuration

| Key                        | Description                   |
| -------------------------- | ----------------------------- |
| `MCP_ENABLED` | Enable authenticated MCP tools and discovery (default false) |
| `MCP_WEBHOOK_KEY` | Optional shared base64-encoded 32-byte encryption key for [ChatGPT event subscriptions](docs/mcp.md#enable-chatgpt-webhooks). Omit for polling only |
| `MCP_WEBHOOK_PROXY_FILE` | Optional path to a secret containing an HTTP CONNECT proxy URL for [webhook requests](docs/mcp.md#webhook-proxy) |
| `MCP_WEBHOOK_PROXY` | Optional inline proxy URL, mutually exclusive with the secret file |
| `MCP_WEBHOOK_DOH` | Optional DNS-over-HTTPS JSON resolver for IPv4 lookup through the proxy |
| `MCP_ORIGIN` | External origin such as `https://api.nbtca.space`, required when MCP is enabled |
| `DB_DATASOURCE`            | PostgreSQL connection string  |
| `ALIYUN_ACCESS_KEY_ID`     | Aliyun access key ID          |
| `ALIYUN_ACCESS_KEY_SECRET` | Aliyun access key secret      |
| `WECHAT_APPID`             | WeChat app ID                 |
| `WECHAT_SECRET`            | WeChat secret                 |
| `WEB_REPAIR_INVITATION_URL` | Absolute HTTPS URL of the approved repair registration page (route `/repair/invitation`). Configure its Logto callback origin before sending invitations. |
| `MAIL_HOST`                | SMTP server host              |
| `MAIL_PORT`                | SMTP port (e.g., 465)         |
| `MAIL_USERNAME`            | SMTP username                 |
| `MAIL_PASSWORD`            | SMTP password                 |
| `TESTING_MAIL_RECEIVER_ADDRESS`    | Mail receiver used for testing (optional)         |
| `LOGTO_APPID`              | Logto app ID                  |
| `LOGTO_APP_SECRET`         | Logto app secret              |
| `LOGTO_ENDPOINT`           | Logto endpoint URL            |
| `LOGTO_WEBHOOK_SECRET`     | Logto webhook signing key     |
| `LOGTO_REPAIR_MEMBER_ROLE_ID` | ID of the `Repair Member` user role. Required to grant a missing role. The management application needs permission to read users and roles and assign user roles. |
| `TESTING_LOGTO_USER_ID`       | Logto test user ID (optional) |
| `GITHUB_OWNER`             | GitHub repo owner             |
| `GITHUB_REPO`              | GitHub repository name        |
| `GITHUB_TOKEN`             | GitHub personal access token  |
| `GITHUB_WEBHOOK_SECRET`    | GitHub webhook signing secret |
| `NSQ_HOST`                 | NSQ daemon host and port      |
| `NSQ_SECRET`               | NSQ secret (optional)         |
| `NSQ_EVENT_TOPIC`          | NSQ event topic name          |
| `NSQ_LOG_TOPIC`            | NSQ log topic name            |
| `SERVER_PORT`              | API server listen port        |

### Consul

You can also use consul to manage the configuration. The configuration will be loaded from Consul if the `CONSUL_HTTP_ADDR` and `CONSUL_HTTP_TOKEN` are set. The key will be used as the prefix for the configuration keys.

| Key                        | Description                   |
| -------------------------- | ----------------------------- |
| `CONSUL_HTTP_ADDR`         | Consul address                |
| `CONSUL_HTTP_TOKEN`        | Consul token                  |
| `CONSUL_KEY`               | Consul key                    |
