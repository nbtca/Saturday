package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/viper"
)

func TestFindActiveUserByEmail(t *testing.T) {
	const email = "member+repair@example.org"
	account := FetchLogtoUsersResponse{Id: "subject", PrimaryEmail: "Member+Repair@example.org"}
	for _, tc := range []struct {
		name      string
		users     []FetchLogtoUsersResponse
		wantMatch bool
	}{
		{"exact", []FetchLogtoUsersResponse{account}, true},
		{"missing", nil, false},
		{"ambiguous", []FetchLogtoUsersResponse{account, account}, false},
		{"different email", []FetchLogtoUsersResponse{{Id: "subject", PrimaryEmail: "member@example.org"}}, false},
		{"suspended", []FetchLogtoUsersResponse{{Id: "subject", PrimaryEmail: email, IsSuspended: true}}, false},
		{"missing ID", []FetchLogtoUsersResponse{{PrimaryEmail: email}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/oidc/token" {
					json.NewEncoder(w).Encode(map[string]any{"access_token": "mock", "expires_in": 1})
					return
				}
				q := r.URL.Query()
				if r.URL.Path != "/api/users" || q.Get("search.primaryEmail") != email || q.Get("mode.primaryEmail") != "exact" || q.Get("page_size") != "2" {
					t.Errorf("unexpected lookup: %s", r.URL)
				}
				json.NewEncoder(w).Encode(tc.users)
			}))
			defer server.Close()
			user, err := MakeLogtoService(server.URL).FindActiveUserByEmail(email)
			if err != nil || (user != nil) != tc.wantMatch || (user != nil && user.Id != account.Id) {
				t.Fatalf("user=%v err=%v", user, err)
			}
		})
	}
}

func TestGrantRepairMemberValidatesConfiguredRole(t *testing.T) {
	id := "provision-role"
	oldID := viper.GetString("logto.repair_member_role_id")
	viper.Set("logto.repair_member_role_id", id)
	defer viper.Set("logto.repair_member_role_id", oldID)
	name := "Repair Admin"
	grants := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oidc/token":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "mock", "expires_in": 1})
		case "/api/roles/" + id:
			json.NewEncoder(w).Encode(LogtoUserRole{Id: id, Name: name, Type: "User"})
		case "/api/users/test-user/roles":
			var payload struct {
				RoleIDs []string `json:"roleIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPost || len(payload.RoleIDs) != 1 || payload.RoleIDs[0] != id {
				t.Errorf("unexpected assignment: %s %v", r.Method, payload)
			}
			grants++
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	l := MakeLogtoService(server.URL)
	if err := l.GrantRepairMember(context.Background(), "test-user"); err == nil || grants != 0 {
		t.Fatal("accepted a role configured as Repair Admin")
	}
	name = "Repair Member"
	if err := l.GrantRepairMember(context.Background(), "test-user"); err != nil || grants != 1 {
		t.Fatalf("grants=%d err=%v", grants, err)
	}
}
