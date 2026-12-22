package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/internal/mcpserver"
	"github.com/stretchr/testify/require"
)

type object = map[string]any

func (f *fixture) extension(t *testing.T, token, method, name string, params object, status int) object {
	t.Helper()
	params["_meta"] = object{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         object{"name": "test", "version": "1"},
		"io.modelcontextprotocol/clientCapabilities": object{"extensions": object{"io.modelcontextprotocol/events": object{}}},
	}
	b, err := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), "POST", f.origin+"/mcp", bytes.NewReader(b))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Method", method)
	req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	if name != "" {
		req.Header.Set("Mcp-Name", name)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	var out object
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	require.Equal(t, status, res.StatusCode, "%v", out)
	return out
}

func TestMCPExtensions(t *testing.T) {
	f := newFixture(t)
	token := f.token(t, "alice", jwt.MapClaims{"scope": "events:read"})
	s := f.connect(t, token)
	require.Contains(t, s.InitializeResult().Capabilities.Extensions, "io.modelcontextprotocol/events")
	tools, err := s.ListTools(t.Context(), nil)
	require.NoError(t, err)
	for _, tool := range tools.Tools {
		require.Contains(t, tool.Meta, "securitySchemes")
		if tool.Name == "get_my_access" || tool.Name == "get_event" || tool.Name == "get_profile" {
			require.NotContains(t, tool.Meta, "ui")
			continue
		}
		require.Equal(t, "ui://nbtca/repairs-v1.html", tool.Meta["ui"].(object)["resourceUri"])
	}
	resources, err := s.ListResources(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, resources.Resources, 2)
	read := &mcp.ReadResourceParams{URI: "ui://nbtca/repairs-v1.html"}
	app, err := s.ReadResource(t.Context(), read)
	require.NoError(t, err)
	require.Equal(t, "text/html;profile=mcp-app", app.Contents[0].MIMEType)
	require.Contains(t, app.Contents[0].Text, "ui/notifications/tool-result")
	icons := s.InitializeResult().ServerInfo.Icons
	require.Len(t, icons, 1)
	require.Contains(t, icons[0].Source, "data:image/png;base64,")
	require.Contains(t, app.Contents[0].Text, icons[0].Source)
	require.Contains(t, app.Contents[0].Meta["ui"].(object), "csp")
	for _, name := range []string{"", "wrong"} {
		mismatch := f.extension(t, token, "events/poll", name, object{"name": "repair.created"}, 400)
		require.EqualValues(t, -32020, mismatch["error"].(object)["code"])
	}
	bad := f.extension(t, token, "events/poll", "repair.created", object{"name": "repair.created", "arguments": object{"private": true}}, 400)
	require.EqualValues(t, -32602, bad["error"].(object)["code"])
	member := f.token(t, "alice", jwt.MapClaims{"scope": "members:read"})
	restricted := f.connect(t, member)
	require.NotContains(t, restricted.InitializeResult().Capabilities.Extensions, "io.modelcontextprotocol/events")
	_, err = restricted.ReadResource(t.Context(), read)
	require.Error(t, err)
	denied := f.extension(t, member, "events/list", "", object{}, 404)
	require.EqualValues(t, -32601, denied["error"].(object)["code"])
}

func testRepairFeed(t *testing.T, f *fixture, db *sql.DB) {
	token := f.token(t, "alice", jwt.MapClaims{"scope": "events:read"})
	list := f.extension(t, token, "events/list", "", object{}, 200)
	require.Contains(t, list, "result")
	desc := list["result"].(object)["events"].([]any)[0].(object)
	require.Equal(t, "repair.created", desc["name"])
	require.Equal(t, []any{"poll"}, desc["delivery"])

	poll := func(cursor any, params object) object {
		params["name"] = "repair.created"
		params["cursor"] = cursor
		out := f.extension(t, token, "events/poll", "repair.created", params, 200)
		require.Contains(t, out, "result")
		return out["result"].(object)
	}
	start := poll(nil, object{})
	require.Empty(t, start["events"])
	insert := `INSERT INTO event(number,requester_id,model,problem,phone,gmt_create,gmt_modified)
 VALUES ($1,(SELECT user_id FROM client_profile WHERE client_id=1),'Laptop','Private','5551234',now(),now())`
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(insert, 99)
	require.NoError(t, err)
	require.Empty(t, poll(start["cursor"], object{})["events"])
	require.NoError(t, tx.Rollback())
	for _, id := range []int{8, 6} {
		_, err = db.Exec(insert, id)
		require.NoError(t, err)
	}
	first := poll(start["cursor"], object{"maxEvents": 1})
	require.Equal(t, true, first["hasMore"])
	require.Equal(t, first, poll(start["cursor"], object{"maxEvents": 1}))
	item := first["events"].([]any)[0].(object)
	require.Equal(t, object{"eventId": float64(8)}, item["data"])
	require.Equal(t, "8", item["eventId"])
	second := poll(first["cursor"], object{})
	require.Equal(t, false, second["hasMore"])
	require.Equal(t, "6", second["events"].([]any)[0].(object)["eventId"])
	require.Empty(t, poll(second["cursor"], object{})["events"])
	require.True(t, poll("expired", object{})["truncated"].(bool))
	_, err = db.Exec("UPDATE repair_journal SET occurred_at = now() - interval '1 day' WHERE name='repair.created'")
	require.NoError(t, err)
	expired := poll(start["cursor"], object{"maxAgeMs": 1000})
	require.Empty(t, expired["events"])
	require.Equal(t, true, expired["truncated"])
}

func TestMCPWebhookDiscovery(t *testing.T) {
	hooks, err := mcpserver.NewWebhooks(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	require.NoError(t, err)
	f := newFixtureWithHooks(t, hooks)
	token := f.token(t, "alice", jwt.MapClaims{"scope": "events:read"})
	discover := f.extension(t, token, "server/discover", "", object{}, 200)
	caps := discover["result"].(object)["capabilities"].(object)
	require.Contains(t, caps, "events")
	require.Contains(t, caps["extensions"], "io.modelcontextprotocol/events")
	members := f.token(t, "bob", jwt.MapClaims{"scope": "members:read"})
	restricted := f.extension(t, members, "server/discover", "", object{}, 200)
	require.NotContains(t, restricted["result"].(object)["capabilities"], "events")
	args := object{"name": "repair.created", "delivery": object{"mode": "webhook", "url": "https://127.0.0.1/test", "secret": "whsec_bad"}}
	f.extension(t, token, "events/subscribe", "repair.created", args, 400)
	f.extension(t, members, "events/subscribe", "repair.created", args, 404)
	f.extension(t, token, "events/unsubscribe", "repair.created", args, 400)
	// Legacy ChatGPT clients send initialize without any MCP routing headers.
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	req, err := http.NewRequest("POST", f.origin+"/mcp", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	var legacy object
	require.NoError(t, json.NewDecoder(res.Body).Decode(&legacy))
	require.Contains(t, legacy, "result")
	require.Contains(t, legacy["result"].(object)["capabilities"], "events")
}

func testRepairTransitions(t *testing.T, f *fixture, db *sql.DB) {
	token := f.token(t, "kim", jwt.MapClaims{"scope": "events:read"})
	poll := func(name string, cursor any, args object) object {
		out := f.extension(t, token, "events/poll", name, object{"name": name, "cursor": cursor, "arguments": args}, 200)
		require.Contains(t, out, "result")
		return out["result"].(object)
	}
	const assigned = "repair.assigned"
	const status = "repair.status_changed"
	start := poll(assigned, nil, object{})["cursor"]
	_, err := db.Exec(`
 UPDATE event SET assignee_id=member_uuid('1000000001') WHERE number=8;
 UPDATE event SET assignee_id=member_uuid('1000000001') WHERE number=8;
 UPDATE event SET assignee_id=member_uuid('1000000002') WHERE number=8;
 UPDATE event SET assignee_id=member_uuid('') WHERE number=8;
 UPDATE event SET status='accepted' WHERE number=8;
 UPDATE event SET status='accepted' WHERE number=8;`)
	require.NoError(t, err)
	// Suppress assignments to deactivated users even on replay.
	require.Empty(t, poll(assigned, start, object{})["events"])
	_, err = db.Exec("UPDATE user_role SET role_id=CASE WHEN user_id=account_for('alex') THEN 2 ELSE 4 END WHERE user_id IN (account_for('alex'),account_for('kim'))")
	require.NoError(t, err)
	all := poll(assigned, start, object{})["events"].([]any)
	require.Len(t, all, 2)
	require.NotEqual(t, all[0].(object)["eventId"], all[1].(object)["eventId"])
	filtered := poll(assigned, start, object{"assigneeId": "10000000-0000-4000-8000-000000000002"})["events"].([]any)
	require.Len(t, filtered, 1)
	require.Equal(t, object{"eventId": float64(8), "assigneeId": "10000000-0000-4000-8000-000000000002"}, filtered[0].(object)["data"])
	changes := poll(status, start, object{})["events"].([]any)
	require.Len(t, changes, 1)
	require.Equal(t, object{"eventId": float64(8), "status": "accepted"}, changes[0].(object)["data"])
	require.Empty(t, poll(status, start, object{"eventId": 6})["events"])
	require.Empty(t, poll(status, start, object{"status": "closed"})["events"])
	require.Empty(t, poll("repair.created", start, object{})["events"])
}

func testWebhookRequests(t *testing.T, db *sql.DB) {
	hooks, err := mcpserver.NewWebhooks(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	require.NoError(t, err)
	f := newFixtureWithHooks(t, hooks)
	token := f.token(t, "alice", jwt.MapClaims{"scope": "events:read"})
	list := f.extension(t, token, "events/list", "", object{}, 200)
	types := list["result"].(object)["events"].([]any)
	require.Len(t, types, 4)
	for i, name := range []string{"repair.created", "repair.assigned", "repair.status_changed", "repair.request_updated"} {
		desc := types[i].(object)
		require.Equal(t, name, desc["name"])
		require.ElementsMatch(t, []any{"webhook", "poll"}, desc["delivery"])
	}

	session := f.connect(t, token)
	profile, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_profile", Arguments: object{}})
	require.NoError(t, err)
	owner := profile.StructuredContent.(object)["id"]
	// Seed the same-owner verification cache without any external traffic.
	// The local TLS receiver test exercises the actual challenge and signatures.
	const endpoint = "https://receiver.invalid/callback"
	sum := sha256.Sum256([]byte(endpoint))
	_, err = db.Exec(`INSERT INTO repair_subscription
 (id,owner_id,endpoint_hash,verified_at,credentials,name,event_id,assignee_id,status,position,expires_at)
 VALUES ('fixture',$1,$2,now(),'','repair.assigned',0,NULL,'',0,now()+interval '1 minute')`, owner, base64.RawURLEncoding.EncodeToString(sum[:]))
	require.NoError(t, err)
	const name = "repair.status_changed"
	destination := object{"mode": "webhook", "url": endpoint, "secret": "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))}
	// Also exercise the legacy ChatGPT request with empty filters, null
	// cursor and no MCP routing headers. The fixture only caches verification.
	for _, method := range []string{"events/subscribe", "events/unsubscribe"} {
		d := object{"mode": "webhook", "url": endpoint}
		if method == "events/subscribe" {
			d["secret"] = destination["secret"]
		}
		body, err := json.Marshal(object{"jsonrpc": "2.0", "id": 2, "method": method, "params": object{
			"name": "repair.created", "arguments": object{}, "cursor": nil, "delivery": d,
		}})
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.origin+"/mcp", bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", "2025-03-26")
		response, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		var reply object
		err = json.NewDecoder(response.Body).Decode(&reply)
		response.Body.Close()
		require.NoError(t, err)
		require.Contains(t, reply, "result")
		if method == "events/subscribe" {
			require.NotEmpty(t, reply["result"].(object)["id"])
		}
	}
	args := object{"name": name, "arguments": object{"eventId": 8, "status": "closed"}, "delivery": destination, "ttlMs": 30000, "cursor": "0", "maxAgeMs": 60000}
	out := f.extension(t, token, "events/subscribe", name, args, 200)
	require.Contains(t, out, "result")
	result := out["result"].(object)
	require.NotEmpty(t, result["id"])
	require.NotEmpty(t, result["refreshBefore"])
	require.True(t, result["truncated"].(bool))
	require.Equal(t, "complete", result["resultType"])
	again := f.extension(t, token, "events/subscribe", name, args, 200)
	require.Equal(t, result["id"], again["result"].(object)["id"])
	private := object{"name": "repair.request_updated", "arguments": object{}, "delivery": destination}
	watch := f.extension(t, token, "events/subscribe", "repair.request_updated", private, 200)
	require.Contains(t, watch, "result")
	var bound bool
	require.NoError(t, db.QueryRow("SELECT recipient<>'' FROM repair_subscription WHERE id=$1", watch["result"].(object)["id"]).Scan(&bound))
	require.True(t, bound)
	delete(destination, "secret")
	f.extension(t, token, "events/unsubscribe", "repair.request_updated", private, 200)
	out = f.extension(t, token, "events/unsubscribe", name, args, 200)
	require.Contains(t, out, "result")
	_, err = db.Exec("DELETE FROM repair_subscription WHERE id='fixture'")
	require.NoError(t, err)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM repair_subscription").Scan(&count))
	require.Zero(t, count)
}

func TestMCPRepairSkill(t *testing.T) {
	const uri = "skill://nbtca/repairs/SKILL.md"
	f := newFixture(t)
	token := f.token(t, "alice", jwt.MapClaims{"scope": "events:read"})
	s := f.connect(t, token)
	require.Contains(t, s.InitializeResult().Capabilities.Extensions, "io.modelcontextprotocol/skills")
	list := f.extension(t, token, "skills/list", "", object{}, 200)["result"].(object)
	require.Equal(t, "complete", list["resultType"])
	require.Equal(t, "private", list["cacheScope"])
	entries := list["skills"].([]any)
	require.Len(t, entries, 1)
	get := f.extension(t, token, "skills/get", "", object{"uri": uri}, 200)["result"].(object)
	require.Equal(t, entries[0], get["skill"])
	entry := get["skill"].(object)
	require.Equal(t, uri, entry["uri"])
	require.Equal(t, "repairs", entry["frontmatter"].(object)["name"])
	data, err := os.ReadFile("plugins/nbtca/skills/repairs/SKILL.md")
	require.NoError(t, err)
	require.Equal(t, []any{object{"uri": uri, "digest": fmt.Sprintf("sha256:%x", sha256.Sum256(data)), "size": float64(len(data))}}, entry["resources"])
	read := &mcp.ReadResourceParams{URI: uri}
	result, err := s.ReadResource(t.Context(), read)
	require.NoError(t, err)
	require.Len(t, result.Contents, 1)
	require.Equal(t, "text/markdown", result.Contents[0].MIMEType)
	require.Equal(t, string(data), result.Contents[0].Text)
	bad := f.extension(t, token, "skills/get", "", object{"uri": "skill://unknown/SKILL.md"}, 400)
	require.EqualValues(t, -32602, bad["error"].(object)["code"])
	member := f.token(t, "alice", jwt.MapClaims{"scope": "members:read"})
	restricted := f.connect(t, member)
	require.NotContains(t, restricted.InitializeResult().Capabilities.Extensions, "io.modelcontextprotocol/skills")
	_, err = restricted.ReadResource(t.Context(), read)
	require.Error(t, err)
}
