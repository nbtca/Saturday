package main

import (
	"database/sql"
	"encoding/json"
	"github.com/spf13/viper"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nbtca/saturday/router"
	"github.com/nbtca/saturday/util"
	"github.com/stretchr/testify/require"
)

func testMembershipLifecycle(t *testing.T, db *sql.DB) {
	api := router.SetupRouter()
	var alex, kim string
	require.NoError(t, db.QueryRow("SELECT account_for('alex'),account_for('kim')").Scan(&alex, &kim))
	admin := util.GenToken("admin", kim)
	member := util.GenToken("member", alex)
	send := func(method, path, token string, status int, body ...string) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(strings.Join(body, "")))
		if len(body) > 0 {
			r.Header.Set("Content-Type", "application/json")
		}
		r.Header.Set("Authorization", token)
		response := httptest.NewRecorder()
		api.ServeHTTP(response, r)
		require.Equal(t, status, response.Code, response.Body.String())
		return response.Body.String()
	}
	request := func(method, path, token string, status int, body ...string) string {
		t.Helper()
		return send(method, "/v3"+path, token, status, body...)
	}
	require.Contains(t, request("GET", "/me", member, 200), alex)
	require.NotContains(t, send("GET", "/v2/member/events/1", admin, 200), "5551234")
	send("PUT", "/v2/member", member, 200, `{"MemberId":"","alias":"Alex","avatar":"","profile":"Legacy bio","phone":"","qq":""}`)
	require.Contains(t, request("GET", "/me", member, 200), "Legacy bio")
	request("GET", "/members/1000000001", "", 422)
	require.Contains(t, request("GET", "/member", member, 200), `"studentId":"1000000001"`)
	require.Contains(t, request("PATCH", "/member", member, 200, `{"visibility":"private"}`), `"visibility":"private"`)
	require.NotContains(t, request("GET", "/events/1", "", 200), alex)
	require.NotContains(t, send("GET", "/v2/events/1", "", 200), "1000000001")
	require.NotContains(t, send("GET", "/v2/members", "", 200), "1000000001")
	require.NotContains(t, send("GET", "/v2/member/events/1", admin, 200), "1000000001")
	require.NotContains(t, send("GET", "/v2/events?memberId=1000000001", "", 200), "Laptop")
	require.Contains(t, send("GET", "/v2/member/events/1", member, 200), `"memberId":"1000000001"`)
	require.NotContains(t, request("GET", "/events?assigneeId="+alex, "", 200), "Laptop")
	require.NotContains(t, request("GET", "/members", "", 200), "Alex")
	_, err := db.Exec("UPDATE users SET bio='legacy 1000000001' WHERE id=$1", alex)
	require.NoError(t, err)
	request("PATCH", "/member", member, 422, `{"visibility":"public"}`)
	request("PATCH", "/member", member, 422, `{"visibility":"members"}`)
	require.NotContains(t, request("GET", "/members", "", 200), "1000000001")
	request("PATCH", "/me", member, 200, `{"bio":""}`)
	request("PATCH", "/member", member, 200, `{"visibility":"public"}`)
	request("PUT", "/member/notification-preferences", member, 200, `{"preferences":[{"notificationType":"event_status_changed","enabled":false}]}`)
	require.NotContains(t, request("GET", "/member/notification-preferences", member, 200), `"enabled":true`)
	request("PATCH", "/me", member, 422, `{"alias":"1000000001"}`)
	require.Contains(t, request("PATCH", "/me", member, 200, `{"bio":"Volunteer technician"}`), "Volunteer technician")
	request("GET", "/events/1/contact", "", 401)
	request("GET", "/events/1/contact", admin, 404)
	var contact map[string]any
	require.NoError(t, json.Unmarshal([]byte(request("GET", "/events/1/contact", member, 200)), &contact))
	delete(contact, "$schema")
	require.Equal(t, map[string]any{"channel": "phone", "value": "5551234"}, contact)
	require.Contains(t, request("GET", "/events/1", member, 200), `"isAssignee":true`)
	require.NotContains(t, request("GET", "/events/1", "", 200), "private notes")
	require.NotContains(t, request("GET", "/member/events/1", member, 200), "5551234")
	require.NotContains(t, request("GET", "/member/events", member, 200), "5551234")
	request("DELETE", "/members/"+alex, admin, 409)
	request("DELETE", "/members/"+kim, member, 401)
	// A second member has no assignments and can be removed and restored.
	var other string
	require.NoError(t, db.QueryRow("UPDATE users SET alias='PrivateAlias' WHERE logto_id='alice' RETURNING id").Scan(&other))
	// A Logto access token can retain the provider role after local removal.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oidc/me" || r.Header.Get("Authorization") != "Bearer dual-role" {
			http.Error(w, "unauthorized", 401)
			return
		}
		io.WriteString(w, `{"sub":"alice","roles":["Repair Member"]}`)
	}))
	defer provider.Close()
	previous := viper.GetString("logto.endpoint")
	viper.Set("logto.endpoint", provider.URL)
	defer viper.Set("logto.endpoint", previous)
	t.Cleanup(func() {
		_, err := db.Exec("DELETE FROM user_role WHERE user_id=$1", other)
		require.NoError(t, err)
		_, err = db.Exec("DELETE FROM member_profile WHERE user_id=$1", other)
		require.NoError(t, err)
		_, err = db.Exec("UPDATE users SET alias='' WHERE id=$1", other)
		require.NoError(t, err)
	})
	_, err = db.Exec("INSERT INTO member_profile(student_id,user_id,gmt_create,gmt_modified) VALUES('1000000099',$1,now(),now())", other)
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO user_role(user_id,role_id) VALUES ($1,2)", other)
	require.NoError(t, err)
	self := util.GenToken("member", other)
	require.NotContains(t, request("GET", "/members", member, 200), "PrivateAlias")
	require.Contains(t, request("GET", "/members", self, 200), "PrivateAlias")
	_, err = db.Exec("UPDATE member_profile SET visibility='members' WHERE user_id=$1", other)
	require.NoError(t, err)
	require.NotContains(t, request("GET", "/members", "", 200), "PrivateAlias")
	require.Contains(t, request("GET", "/members", member, 200), "PrivateAlias")
	const dual = "Bearer dual-role"
	require.Contains(t, request("GET", "/events/1", dual, 200), `"isOwner":true`)
	require.Contains(t, request("GET", "/events/1/contact", dual, 200), "5551234")
	request("GET", "/events/2/contact", dual, 404)
	require.Contains(t, request("GET", "/member", dual, 200), other)
	require.Contains(t, request("GET", "/client/events/1", dual, 200), "Laptop")
	request("GET", "/client/events/2", dual, 401)
	request("DELETE", "/members/"+other, admin, 204)
	request("GET", "/member", dual, 401)
	require.Contains(t, request("GET", "/client/events/1", dual, 200), "Laptop")
	request("GET", "/client/events/2", dual, 401)
	require.Contains(t, request("GET", "/client/events/1", util.GenToken("client", other), 200), "Laptop")
	request("GET", "/client/events/1", util.GenToken("client", "1"), 401)
	request("GET", "/member", self, 401)
	require.NotContains(t, request("GET", "/members", member, 200), "PrivateAlias")
	request("POST", "/members/"+other+"/restore", admin, 204)
	require.Contains(t, request("GET", "/member", self, 200), "PrivateAlias")
	require.NotContains(t, request("GET", "/members", "", 200), "PrivateAlias")
}
