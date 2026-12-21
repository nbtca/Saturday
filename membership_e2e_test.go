package main

import (
	"database/sql"
	"net/http/httptest"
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
	request := func(method, path, token string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", token)
		response := httptest.NewRecorder()
		api.ServeHTTP(response, r)
		require.Equal(t, status, response.Code, response.Body.String())
		return response.Body.String()
	}
	request("DELETE", "/members/"+alex, admin, 409)
	request("DELETE", "/members/"+kim, member, 401)
	// A second member has no assignments and can be removed and restored.
	var other string
	require.NoError(t, db.QueryRow("INSERT INTO users(logto_id,alias) VALUES('lifecycle','PrivateAlias') RETURNING id").Scan(&other))
	t.Cleanup(func() {
		_, err := db.Exec("DELETE FROM user_role WHERE user_id=$1", other)
		require.NoError(t, err)
		_, err = db.Exec("DELETE FROM member_profile WHERE user_id=$1", other)
		require.NoError(t, err)
		_, err = db.Exec("DELETE FROM users WHERE id=$1", other)
		require.NoError(t, err)
	})
	_, err := db.Exec("INSERT INTO member_profile(student_id,user_id,gmt_create,gmt_modified) VALUES('1000000099',$1,now(),now())", other)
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
	request("DELETE", "/members/"+other, admin, 204)
	request("GET", "/member", self, 401)
	require.NotContains(t, request("GET", "/members", member, 200), "PrivateAlias")
	request("POST", "/members/"+other+"/restore", admin, 204)
	require.Contains(t, request("GET", "/member", self, 200), "PrivateAlias")
	require.NotContains(t, request("GET", "/members", "", 200), "PrivateAlias")
}
