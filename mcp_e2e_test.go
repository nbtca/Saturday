package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/router"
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
 INSERT INTO users(id,logto_id,alias,avatar) VALUES ('10000000-0000-4000-8000-000000000001','alex','Alex','/alex.png'),('10000000-0000-4000-8000-000000000002','kim','Kim','');
 INSERT INTO member_profile(student_id,user_id,phone,gmt_create,gmt_modified) VALUES
 ('1000000001',account_for('alex'),'5551234',now(),now()),('1000000002',account_for('kim'),'',now(),now());
 UPDATE member_profile SET visibility='public' WHERE student_id IN ('1000000001','1000000002');
 INSERT INTO user_role(user_id,role_id) VALUES (account_for('alex'),2),(account_for('kim'),4);
 INSERT INTO client_profile(user_id,gmt_create,gmt_modified) VALUES (account_for('alice'),now(),now()),(account_for('bob'),now(),now());
 INSERT INTO event(number,requester_id,model,problem,assignee_id,phone,gmt_create,gmt_modified,status) VALUES
 (1,account_for('alice'),'Laptop','Screen',account_for('alex'),'5551234',now(),now(),'accepted'),(2,account_for('bob'),'Tablet','Battery',NULL,'5551234',now(),now(),'open');
 INSERT INTO event_log(event_log_id,event_id,description,gmt_create,action) SELECT 1,id,'private notes',now(),'create' FROM event WHERE number=1;`)
	require.NoError(t, err)
	t.Run("Home member display fields", func(t *testing.T) {
		api := router.SetupRouter()
		type display struct{ UserID, Alias, Avatar string }
		want := display{"10000000-0000-4000-8000-000000000001", "Alex", "/alex.png"}
		get := func(path string, target any) {
			t.Helper()
			res := httptest.NewRecorder()
			api.ServeHTTP(res, httptest.NewRequest("GET", "/v3"+path, nil))
			require.Equal(t, 200, res.Code, path)
			require.NotContains(t, res.Body.String(), "1000000001")
			require.NotContains(t, res.Body.String(), `"studentId"`)
			require.NotContains(t, res.Body.String(), `"memberId"`)
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), target))
		}
		var members []display
		get("/members", &members)
		require.Contains(t, members, want)
		var member display
		get("/members/"+want.UserID, &member)
		require.Equal(t, want, member)
		var event struct{ Assignee display }
		get("/events/1", &event)
		require.Equal(t, want, event.Assignee)
	})
	t.Run("REST client compatibility", func(t *testing.T) {
		provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/oidc/me" && r.Header.Get("Authorization") == "Bearer technician" {
				io.WriteString(w, `{"sub":"alex","roles":["Repair Member"]}`)
				return
			}
			if r.URL.Path != "/oidc/me" || r.Header.Get("Authorization") != "Bearer owner" {
				http.Error(w, "denied", 401)
				return
			}
			io.WriteString(w, `{"sub":"alice","roles":[]}`)
		}))
		defer provider.Close()
		previous := viper.GetString("logto.endpoint")
		viper.Set("logto.endpoint", provider.URL)
		defer viper.Set("logto.endpoint", previous)
		server := httptest.NewServer(router.SetupRouter())
		defer server.Close()
		type display struct{ MemberID, Alias, Avatar string }
		want := display{"1000000001", "Alex", "/alex.png"}
		for _, prefix := range []string{"", "/v2"} {
			get := func(path, token string, target any) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+prefix+path, nil)
				require.NoError(t, err)
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				res, err := server.Client().Do(req)
				require.NoError(t, err)
				defer res.Body.Close()
				require.Equal(t, 200, res.StatusCode, prefix+path)
				require.NoError(t, json.NewDecoder(res.Body).Decode(target))
			}
			var members []display
			get("/members", "", &members)
			require.Contains(t, members, want)
			var member display
			get("/members/1000000001", "", &member)
			require.Equal(t, want, member)
			// Existing Home derives the cohort from these two digits.
			require.Equal(t, "2000", "20"+member.MemberID[1:3])
			var event struct {
				Member display
				Phone  string
			}
			get("/events/1", "", &event)
			require.Equal(t, want, event.Member)
			require.Empty(t, event.Phone)

			// Native V2 clients read the nested member and inline contact.
			var detail struct {
				Member            display
				Phone             string
				ClientID, EventID int64
				MemberID          string
			}
			get("/client/events/1", "owner", &detail)
			require.EqualValues(t, 1, detail.ClientID)
			require.EqualValues(t, 1, detail.EventID)
			require.Equal(t, want, detail.Member)
			require.Equal(t, "5551234", detail.Phone)
			var me display
			get("/member", "technician", &me)
			require.Equal(t, want, me)
			detail.Phone = ""
			detail.MemberID = ""
			get("/member/events/1", "technician", &detail)
			require.Equal(t, me.MemberID, detail.MemberID)
			require.Equal(t, me, detail.Member)
			require.Equal(t, "5551234", detail.Phone)
			require.Zero(t, detail.ClientID)
			for _, key := range []string{me.MemberID, "10000000-0000-4000-8000-000000000001"} {
				var tickets []struct {
					EventID int64
					Member  display
				}
				get("/events?memberId="+key, "", &tickets)
				require.Len(t, tickets, 1)
				require.EqualValues(t, 1, tickets[0].EventID)
				require.Equal(t, me, tickets[0].Member)
			}

		}
	})
	t.Run("Membership lifecycle", func(t *testing.T) { testMembershipLifecycle(t, db) })
	t.Run("Home browser", testHome)
	f := newFixture(t)
	connect := func(sub string) *mcp.ClientSession {
		return f.connect(t, f.token(t, sub, nil))
	}
	type args = map[string]any
	call := func(s *mcp.ClientSession, name string, in args) string {
		t.Helper()
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
		require.NoError(t, err)
		require.False(t, result.IsError, "%v", result.Content)
		raw, err := json.Marshal(result)
		require.NoError(t, err)
		// Check keys in structured and JSON text results. Random opaque IDs
		// and the server's base64 icon can contain short substrings like qq.
		wire := strings.ReplaceAll(string(raw), `\"`, `"`)
		for _, field := range []string{"phone", "clientId", "logtoId", "password", "photos", "logs", "qq"} {
			require.NotContains(t, wire, `"`+field+`":`)
		}
		require.NotContains(t, wire, "5551234")
		require.NotContains(t, wire, "private notes")
		out, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		return string(out)
	}
	alice, bob := f.authorize(t, "alice"), connect("bob")
	alex, kim := connect("alex"), f.connect(t, f.token(t, "kim", jwt.MapClaims{"scope": "events:read events:admin"}))
	require.Equal(t, call(alice, "get_profile", args{}), call(connect("alice"), "get_profile", args{}))
	for _, s := range []*mcp.ClientSession{alex, alice} {
		mine := call(s, "list_my_events", args{})
		require.Contains(t, mine, "Laptop")
		require.NotContains(t, mine, "Tablet")
	}
	require.Contains(t, call(bob, "list_my_events", args{}), "Tablet")
	require.JSONEq(t, `{"events":[],"linkRequired":true,"hasMore":false}`, call(connect("unlinked"), "list_my_events", args{}))
	for _, s := range []*mcp.ClientSession{alex, kim, alice} {
		require.Contains(t, call(s, "get_event", args{"eventId": 1}), "history")
	}
	require.NotContains(t, call(bob, "get_event", args{"eventId": 1}), "history")
	// Local admins and legacy role claims cannot elevate a basic grant.
	legacy := f.connect(t, f.token(t, "kim", jwt.MapClaims{"saturday_roles": []string{"Repair Admin"}}))
	unlinked := f.connect(t, f.token(t, "unlinked", jwt.MapClaims{"scope": "events:read events:admin"}))
	for _, session := range []*mcp.ClientSession{connect("kim"), legacy, unlinked} {
		require.NotContains(t, call(session, "get_event", args{"eventId": 1}), "history")
	}
	filtered := call(alex, "list_events", args{"status": "accepted", "assigneeId": "10000000-0000-4000-8000-000000000001"})
	require.Contains(t, filtered, "Laptop")
	require.Contains(t, filtered, `"assigneeId":"10000000-0000-4000-8000-000000000001"`)
	require.Contains(t, call(alice, "get_member", args{"userId": "10000000-0000-4000-8000-000000000001"}), `"userId":"10000000-0000-4000-8000-000000000001"`)
	for _, name := range []string{"get_profile", "get_my_access"} {
		require.NotContains(t, call(alex, name, args{}), `"memberId"`)
	}
	require.NotContains(t, filtered, "Tablet")
	page := call(bob, "list_events", args{"limit": 1, "offset": 1})
	require.Contains(t, page, "Laptop")
	require.NotContains(t, page, "Tablet")
	require.Contains(t, call(alice, "list_members", args{"limit": 1, "offset": 1}), "Kim")
	require.Contains(t, call(alice, "get_member", args{"userId": "10000000-0000-4000-8000-000000000001"}), "Alex")
	for _, tc := range []struct {
		s     *mcp.ClientSession
		name  string
		input args
	}{
		{alice, "list_events", args{"limit": 51}},
		{alice, "list_members", args{"offset": 1000001}},
		{alice, "get_event", args{"eventId": 999}},
	} {
		result, err := tc.s.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.input})
		require.True(t, err != nil || result.IsError)
	}
	// Deactivation takes effect even with previously issued tokens.
	_, err = db.Exec("UPDATE user_role SET role_id = 0 WHERE user_id IN (SELECT id FROM users WHERE logto_id IN ('alex','kim'))")
	require.NoError(t, err)
	for _, session := range []*mcp.ClientSession{alex, kim} {
		require.JSONEq(t, `{"events":[],"linkRequired":true,"hasMore":false}`, call(session, "list_my_events", args{}))
		require.NotContains(t, call(session, "get_event", args{"eventId": 1}), "history")
	}
	// Duplicate links are rejected at write time.
	_, err = db.Exec("INSERT INTO client_profile(user_id,gmt_create,gmt_modified) VALUES (account_for('bob'),now(),now())")
	require.Error(t, err)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM client_profile").Scan(&count))
	require.Equal(t, 2, count)
	testRepairFeed(t, f, db)
	testRepairTransitions(t, f, db)
	testWebhookRequests(t, db)
	t.Run("repair workflow", func(t *testing.T) { testRepairWorkflow(t, f, db) })
	t.Run("HTTP ticket identifiers", func(t *testing.T) {
		var id string
		require.NoError(t, db.QueryRow("SELECT id FROM event WHERE number=1").Scan(&id))
		api := router.SetupRouter()
		for _, key := range []string{"1", id} {
			res := httptest.NewRecorder()
			api.ServeHTTP(res, httptest.NewRequest("GET", "/events/"+key, nil))
			require.Equal(t, 200, res.Code, res.Body.String())
			var body struct {
				ID              string
				Number, EventId int64
			}
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
			require.Equal(t, id, body.ID)
			require.EqualValues(t, 1, body.Number)
			require.Equal(t, body.Number, body.EventId)
		}
		for method, path := range map[string]string{"DELETE": "/admin/events/" + id, "POST": "/admin/events/1/restore"} {
			res := httptest.NewRecorder()
			api.ServeHTTP(res, httptest.NewRequest(method, path, nil))
			require.Equal(t, 401, res.Code)
		}
	})
}
