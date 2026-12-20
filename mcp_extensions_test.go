package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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
		if tool.Name == "get_event" || tool.Name == "get_profile" {
			require.NotContains(t, tool.Meta, "ui")
			continue
		}
		require.Equal(t, "ui://nbtca/repairs-v1.html", tool.Meta["ui"].(object)["resourceUri"])
	}
	resources, err := s.ListResources(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, resources.Resources, 1)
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
	list := f.extension(t, token, "events/list", "", object{}, 200)
	require.Contains(t, list, "result")
	desc := list["result"].(object)["events"].([]any)[0].(object)
	require.Equal(t, "repair.created", desc["name"])
	require.Equal(t, []any{"poll"}, desc["delivery"])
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
	poll := func(cursor any, params object) object {
		params["name"] = "repair.created"
		params["cursor"] = cursor
		out := f.extension(t, token, "events/poll", "repair.created", params, 200)
		require.Contains(t, out, "result")
		return out["result"].(object)
	}
	start := poll(nil, object{})
	require.Empty(t, start["events"])
	insert := `INSERT INTO event(event_id,requester_id,model,problem,phone,gmt_create,gmt_modified)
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
	_, err = db.Exec("UPDATE repair_created SET occurred_at = now() - interval '1 day'")
	require.NoError(t, err)
	expired := poll(start["cursor"], object{"maxAgeMs": 1000})
	require.Empty(t, expired["events"])
	require.Equal(t, true, expired["truncated"])
}
