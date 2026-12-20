#!/bin/sh
# Run from a local Docker host. Never use the application's configured database.
set -eu
cd "$(dirname "$0")/.."
password=$(openssl rand -hex 16)
db=$(docker run --rm -d --tmpfs /var/lib/postgresql/data -p 127.0.0.1::5432 \
  -e POSTGRES_PASSWORD="$password" -e POSTGRES_DB=saturday_mcp_test postgres:17-alpine)
trap 'docker rm -fv "$db" >/dev/null' EXIT
trap 'exit 1' INT TERM
for i in $(seq 1 60); do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres -d saturday_mcp_test >/dev/null; then
    break
  fi
  if [ "$i" = 60 ]; then docker logs "$db"; exit 1; fi
  sleep 1
done
port=$(docker port "$db" 5432/tcp | cut -d: -f2)
MCP_TEST_DB="postgres://postgres:$password@127.0.0.1:$port/saturday_mcp_test?sslmode=disable" \
  go test -count=1 -timeout=90s . -run '^TestMCP'

# Exercise an upgrade and rollback separately from the fresh-install MCP suite.
docker exec "$db" createdb -U postgres saturday_identity_test
IDENTITY_TEST_DB="postgres://postgres:$password@127.0.0.1:$port/saturday_identity_test?sslmode=disable" \
  go test -count=1 -timeout=90s ./repo -run '^TestIdentityMigration$'
TEST_DB_DATASOURCE="postgres://postgres:$password@127.0.0.1:$port/saturday_identity_test?sslmode=disable" \
  go test -count=1 -timeout=90s ./repo
