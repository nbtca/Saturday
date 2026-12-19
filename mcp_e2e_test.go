package main

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

func TestMCPPostgres(t *testing.T) {
	dsn := os.Getenv("MCP_TEST_DB")
	if dsn == "" {
		t.Skip("run scripts/test-mcp.sh for disposable PostgreSQL")
	}
	target, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "postgres", target.Scheme)
	require.Equal(t, "127.0.0.1", target.Hostname())
	require.Equal(t, "/saturday_mcp_test", target.Path)
	viper.Set("db.dataSource", dsn)
	repo.InitDB()
	t.Cleanup(repo.CloseDB)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`
 INSERT INTO member(member_id,alias,logto_id,phone,gmt_create,gmt_modified) VALUES
 ('1000000001','Alex','alex','5551234',now(),now()),('1000000002','Kim','kim','',now(),now());
 INSERT INTO member_role_relation(member_id,role_id) VALUES ('1000000001',2),('1000000002',4);
 INSERT INTO client(client_id,logto_id,gmt_create,gmt_modified) VALUES (1,'alice',now(),now()),(2,'bob',now(),now());
 INSERT INTO event(event_id,client_id,model,problem,member_id,phone,gmt_create,gmt_modified) VALUES
 (1,1,'Laptop','Screen','1000000001','5551234',now(),now()),(2,2,'Tablet','Battery','','5551234',now(),now());
 INSERT INTO event_event_status_relation(event_id,event_status_id) VALUES (1,2),(2,1);
 INSERT INTO event_log(event_log_id,event_id,description,gmt_create) VALUES (1,1,'private notes',now());
 INSERT INTO event_event_action_relation(event_log_id,event_action_id) VALUES(1,1);`)
	require.NoError(t, err)
	f := newFixture(t)
	connect := func(sub string, roles ...string) *mcp.ClientSession {
		return f.connect(t, f.token(t, sub, append([]string{}, roles...), nil))
	}
	type args = map[string]any
	call := func(s *mcp.ClientSession, name string, in args) string {
		t.Helper()
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
		require.NoError(t, err)
		require.False(t, result.IsError, "%v", result.Content)
		raw, err := json.Marshal(result)
		require.NoError(t, err)
		for _, field := range []string{"phone", "5551234", "private notes", "clientId", "logtoId", "password", "photos", "logs", "qq"} {
			require.NotContains(t, string(raw), field)
		}
		out, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		return string(out)
	}
	alice, bob := f.authorize(t, "alice"), connect("bob")
	alex, kim := connect("alex", "Repair Member"), connect("kim", "Repair Admin")
	for _, s := range []*mcp.ClientSession{alex, alice} {
		mine := call(s, "list_my_events", args{})
		require.Contains(t, mine, "Laptop")
		require.NotContains(t, mine, "Tablet")
	}
	require.Contains(t, call(bob, "list_my_events", args{}), "Tablet")
	require.JSONEq(t, `{"events":[]}`, call(connect("unlinked"), "list_my_events", args{}))
	for _, s := range []*mcp.ClientSession{alex, kim, alice} {
		require.Contains(t, call(s, "get_event", args{"eventId": 1}), "history")
	}
	require.NotContains(t, call(bob, "get_event", args{"eventId": 1}), "history")
	require.NotContains(t, call(connect("alex"), "get_event", args{"eventId": 1}), "history")
	filtered := call(alex, "list_events", args{"status": "accepted", "memberId": "1000000001"})
	require.Contains(t, filtered, "Laptop")
	require.NotContains(t, filtered, "Tablet")
	page := call(bob, "list_events", args{"limit": 1, "offset": 1})
	require.Contains(t, page, "Laptop")
	require.NotContains(t, page, "Tablet")
	require.Contains(t, call(alice, "list_members", args{"limit": 1, "offset": 1}), "Kim")
	require.Contains(t, call(alice, "get_member", args{"memberId": "1000000001"}), "Alex")
	for _, tc := range []struct {
		s     *mcp.ClientSession
		name  string
		input args
	}{
		{alice, "list_events", args{"limit": 51}},
		{alice, "list_members", args{"offset": 1000001}},
		{alice, "get_event", args{"eventId": 999}},
		{connect("unknown", "Repair Member"), "list_my_events", args{}},
	} {
		result, err := tc.s.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.input})
		require.True(t, err != nil || result.IsError)
	}
	_, err = db.Exec("INSERT INTO client(client_id,logto_id,gmt_create,gmt_modified) VALUES (3,'bob',now(),now())")
	require.NoError(t, err)
	denied, err := bob.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_my_events", Arguments: args{}})
	require.NoError(t, err)
	require.True(t, denied.IsError)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM client").Scan(&count))
	require.Equal(t, 3, count)
}
