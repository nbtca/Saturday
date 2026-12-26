# Saturday

Saturday powers NBTCA’s repair service. Clients can submit and track repair requests, and technicians can manage their assignments.

## REST API

Use `https://api.nbtca.space/v2` for existing REST clients. The [V2 reference](https://api.nbtca.space/v2/docs) and [V3 preview](https://api.nbtca.space/v3/docs) each publish their own OpenAPI specification. The [versioning guide](docs/api/index.md) covers local URLs and proxy compatibility.

To check connectivity, run `curl https://api.nbtca.space/v2/ping`.

## MCP

Add [https://api.nbtca.space/mcp](https://api.nbtca.space/mcp) to your MCP client as a Streamable HTTP server, then sign in when prompted. Try asking “Show me my repair requests.”

For ChatGPT and Codex, see [Install the NBTCA plugin](docs/mcp.md#install-the-nbtca-plugin).
