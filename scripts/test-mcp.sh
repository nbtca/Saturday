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
export MCP_TEST_DB="postgres://postgres:$password@127.0.0.1:$port/saturday_mcp_test?sslmode=disable"
go test -count=1 -timeout=240s . -run '^TestMCP'
go test -count=1 -timeout=60s ./internal/mcpserver
# Explicit fixture IDs do not advance PostgreSQL identity sequences.
run_sql() {
  docker exec -i "$db" psql -X -v ON_ERROR_STOP=1 -U postgres -d saturday_mcp_test -1 -f - >/dev/null
}
run_sql <<'SQL'
SELECT setval(pg_get_serial_sequence('event','number'), max(number)) FROM event;
SELECT setval(pg_get_serial_sequence('event_log','event_log_id'), max(event_log_id)) FROM event_log;
INSERT INTO event_photo(event_id,object_key,uploader_id,gmt_create)
SELECT id,'migration-photo',account_for('alex'),now() FROM event WHERE number=1;
SQL
TEST_DB_DATASOURCE="$MCP_TEST_DB" go test -count=1 -timeout=60s ./repo -run '^Test(EventIdentityAndVisibility|CreateEventPhotosChecksCapacityUnderLock)$'

# Exercise both directions against populated tables before discarding the database.
run_sql < migrations/000025_membership_identity.down.sql
# This database started at latest, so every client is new since the upgrade.
{ echo 'CREATE TEMP TABLE client_rollback(user_id uuid PRIMARY KEY,client_id bigint UNIQUE NOT NULL);'
  cat migrations/000024_client_identity.down.sql
} | run_sql
run_sql < migrations/000023_audit_actor.down.sql
run_sql < migrations/000022_assignment_identity.down.sql
run_sql < migrations/000021_user_identity_transition.down.sql
run_sql < migrations/000020_membership_visibility.down.sql
run_sql < migrations/000019_user_bio.down.sql
run_sql < migrations/000018_remove_setting.down.sql
run_sql < migrations/000017_user_display_fields.down.sql
run_sql < migrations/000016_remove_member_password.down.sql
run_sql < migrations/000015_mcp_repairs.down.sql
run_sql < migrations/000014_event_identity.down.sql
for migration in migrations/000013_repair_users.down.sql migrations/000012_users.down.sql \
  migrations/000011_repair_webhooks.down.sql migrations/000011_repair_webhooks.up.sql \
  migrations/000012_users.up.sql migrations/000013_repair_users.up.sql; do
  docker exec -i "$db" psql -X -v ON_ERROR_STOP=1 -U postgres -d saturday_mcp_test -1 -f - < "$migration" >/dev/null
done

run_sql <<'SQL'
-- Simulate a legacy log whose action insert was rolled back.
INSERT INTO event_log(event_id,description,gmt_create) VALUES (1,'incomplete',now());
SQL
run_sql < migrations/000014_event_identity.up.sql
run_sql <<'SQL'
DO $$ BEGIN
  IF NOT EXISTS (
    SELECT FROM event e
    JOIN event_log l ON l.event_id=e.id AND l.action='create'
    JOIN event_log missing ON missing.event_id=e.id AND missing.description='incomplete' AND missing.action IS NULL
    JOIN event_photo p ON p.event_id=e.id AND p.object_key='migration-photo'
    JOIN repair_journal j ON j.event_id=e.id AND j.event_number=e.number
    WHERE e.number=1 AND e.status='accepted'
  ) THEN RAISE EXCEPTION 'event migration lost ticket history'; END IF;
END $$;
SQL

# Exercise an upgrade and rollback separately from the fresh-install MCP suite.
docker exec "$db" createdb -U postgres saturday_identity_test
IDENTITY_TEST_DB="postgres://postgres:$password@127.0.0.1:$port/saturday_identity_test?sslmode=disable" \
  go test -count=1 -timeout=90s ./repo -run '^TestIdentityMigration$'
TEST_DB_DATASOURCE="postgres://postgres:$password@127.0.0.1:$port/saturday_identity_test?sslmode=disable" \
  go test -count=1 -timeout=90s ./repo
