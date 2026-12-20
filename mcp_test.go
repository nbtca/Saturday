package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v4"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/internal/mcpserver"
	"github.com/nbtca/saturday/router"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

type fixture struct {
	origin, issuer string
	key            ed25519.PrivateKey
	oauth          *http.ServeMux
}

func newFixture(t *testing.T) *fixture {
	return newFixtureWithHooks(t, nil)
}

func newFixtureWithHooks(t *testing.T, hooks *mcpserver.Webhooks) *fixture {
	t.Helper()
	t.Cleanup(viper.Reset)
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	mux := http.NewServeMux()
	mux.HandleFunc("/oidc/jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: pub, Use: "sig", Algorithm: "EdDSA"}}})
	})
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	api := httptest.NewUnstartedServer(nil)
	origin := "http://" + api.Listener.Addr().String()
	viper.Set("mcp.enabled", true)
	viper.Set("mcp.origin", origin)
	viper.Set("logto.endpoint", provider.URL)
	api.Config.Handler = router.SetupRouterWithWebhooks(hooks)
	api.Start()
	t.Cleanup(api.Close)
	return &fixture{origin, provider.URL + "/oidc", key, mux}
}

func (f *fixture) token(t *testing.T, sub string, overrides jwt.MapClaims) string {
	t.Helper()
	claims := jwt.MapClaims{"iss": f.issuer, "aud": f.origin, "sub": sub, "exp": time.Now().Add(time.Hour).Unix(), "scope": "events:read members:read"}
	for k, v := range overrides {
		claims[k] = v
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(f.key)
	require.NoError(t, err)
	return raw
}

func TestMCPDisabled(t *testing.T) {
	r := router.SetupRouter()
	for _, path := range []string{"/mcp", "/.well-known/oauth-protected-resource"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 404, w.Code)
	}
}

func TestMCPAuth(t *testing.T) {
	f := newFixture(t)
	check := func(token, origin string, status int) {
		t.Helper()
		req, err := http.NewRequest("POST", f.origin+"/mcp", nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, status, res.StatusCode)
		if status == 401 {
			require.Contains(t, res.Header.Get("WWW-Authenticate"), f.origin+"/.well-known/oauth-protected-resource")
		}
	}
	check("", "", 401)
	check("legacy.jwt.token", "", 401)
	check("", "https://untrusted.example", 403)
	for _, invalid := range []jwt.MapClaims{{"iss": "other"}, {"aud": "web-client"}, {"exp": 1}, {"aud": f.origin + "/mcp"}, {"aud": []string{f.origin, "other"}}, {"sub": ""}, {"sub": "  "}, {"scope": 123}} {
		check(f.token(t, "client", invalid), "", 401)
	}
	check(f.token(t, "client", jwt.MapClaims{"scope": "other"}), "", 403)
	other := *f
	_, other.key, _ = ed25519.GenerateKey(rand.Reader)
	check(other.token(t, "client", nil), "", 401)
}

func (f *fixture) connect(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	transport := &mcp.StreamableClientTransport{Endpoint: f.origin + "/mcp", HTTPClient: oauth2.NewClient(t.Context(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}))}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), transport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { session.Close() })
	return session
}

func TestMCPScopes(t *testing.T) {
	f := newFixture(t)
	res, err := http.Get(f.origin + "/.well-known/oauth-protected-resource")
	require.NoError(t, err)
	defer res.Body.Close()
	var metadata struct {
		Resource string   `json:"resource"`
		Scopes   []string `json:"scopes_supported"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&metadata))
	require.Equal(t, f.origin, metadata.Resource)
	require.ElementsMatch(t, []string{"events:read", "events:read:all", "members:read", "repairs:request", "repairs:work", "repairs:review", "repairs:contact", "repairs:photos"}, metadata.Scopes)
	elevated := f.connect(t, f.token(t, "kim", jwt.MapClaims{"scope": "events:read:all"}))
	list, err := elevated.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, list.Tools, 5)
	_, err = elevated.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_members", Arguments: map[string]any{}})
	require.Error(t, err)
	s := f.connect(t, f.token(t, "client", jwt.MapClaims{"scope": "members:read"}))
	tools, err := s.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, tools.Tools, 3)
	_, err = s.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_events", Arguments: map[string]any{}})
	require.Error(t, err)
	events := f.connect(t, f.token(t, "client", jwt.MapClaims{"scope": "events:read"}))
	tools, err = events.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, tools.Tools, 5)
	_, err = events.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_members", Arguments: map[string]any{}})
	require.Error(t, err)
}

// Exercise discovery and PKCE using the real SDK. Only the external authorization
// server and the interactive sign-in/consent step are simulated.
func (f *fixture) authorize(t *testing.T, subject string) *mcp.ClientSession {
	t.Helper()
	const clientID = "https://client.example/metadata.json"
	const callback = "http://127.0.0.1:8000/callback"
	f.oauth.HandleFunc("/oidc/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                f.issuer,
			"authorization_endpoint":                f.issuer + "/auth",
			"token_endpoint":                        f.issuer + "/token",
			"code_challenge_methods_supported":      []string{"S256"},
			"response_types_supported":              []string{"code"},
			"client_id_metadata_document_supported": true,
			"token_endpoint_auth_methods_supported": []string{"none"},
		})
	})
	access := f.token(t, subject, nil)
	f.oauth.HandleFunc("/oidc/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("resource") != f.origin || r.FormValue("client_id") != clientID || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != r.FormValue("code") {
			http.Error(w, "bad exchange", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 3600})
	})
	for _, allow := range []bool{false, true} {
		handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
			ClientIDMetadataDocumentConfig: &auth.ClientIDMetadataDocumentConfig{URL: clientID}, RedirectURL: callback,
			AuthorizationCodeFetcher: func(ctx context.Context, a *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
				u, err := url.Parse(a.URL)
				if err != nil {
					return nil, err
				}
				q := u.Query()
				if q.Get("client_id") != clientID || q.Get("resource") != f.origin || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != callback || (q.Get("scope") != "events:read members:read" && q.Get("scope") != "members:read events:read") {
					return nil, errors.New("invalid authorization request")
				}
				if !allow {
					return nil, errors.New("consent denied")
				}
				return &auth.AuthorizationResult{Code: q.Get("code_challenge"), State: q.Get("state")}, nil
			},
		})
		require.NoError(t, err)
		s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: f.origin + "/mcp", OAuthHandler: handler}, nil)
		if !allow {
			require.ErrorContains(t, err, "consent denied")
			continue
		}
		require.NoError(t, err)
		t.Cleanup(func() { s.Close() })
		return s
	}
	t.Fatal("authorization failed")
	return nil
}

func TestMCPCIMD(t *testing.T) {
	s := newFixture(t).authorize(t, "client")
	list, err := s.ListTools(t.Context(), nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		require.True(t, tool.Annotations.ReadOnlyHint)
	}
	require.ElementsMatch(t, []string{"get_profile", "get_my_access", "list_events", "list_my_events", "get_event", "list_members", "get_member"}, names)
}

func TestMCPProfile(t *testing.T) {
	f := newFixture(t)
	read := func(sub string, claims jwt.MapClaims) map[string]any {
		t.Helper()
		s := f.connect(t, f.token(t, sub, claims))
		list, err := s.ListTools(t.Context(), nil)
		require.NoError(t, err)
		var marked []string
		for _, tool := range list.Tools {
			if tool.Meta["openai/profile"] != true {
				continue
			}
			marked = append(marked, tool.Name)
			require.True(t, tool.Annotations.ReadOnlyHint)
			require.False(t, *tool.Annotations.DestructiveHint)
			require.False(t, *tool.Annotations.OpenWorldHint)
			require.Equal(t, []any{map[string]any{"type": "oauth2", "scopes": []any{}}}, tool.Meta["securitySchemes"])
			require.Equal(t, map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, tool.InputSchema)
			schema := tool.OutputSchema.(map[string]any)
			require.Equal(t, []any{"id"}, schema["required"])
			require.Equal(t, false, schema["additionalProperties"])
			id := schema["properties"].(map[string]any)["id"].(map[string]any)
			require.EqualValues(t, 1, id["minLength"])
			require.Equal(t, `\S`, id["pattern"])
		}
		require.Equal(t, []string{"get_profile"}, marked)
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_profile", Arguments: map[string]any{}})
		require.NoError(t, err)
		require.False(t, result.IsError)
		require.Len(t, result.Content, 1)
		encoded, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		require.JSONEq(t, string(encoded), result.Content[0].(*mcp.TextContent).Text)
		denied, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_profile", Arguments: map[string]any{"id": "another-account"}})
		require.True(t, err != nil || denied.IsError)
		return result.StructuredContent.(map[string]any)
	}
	alice := read("alice", jwt.MapClaims{"scope": "events:read", "name": " Alice ", "nickname": "Al", "email": "private@example.org"})
	id := alice["id"].(string)
	require.NotEmpty(t, strings.TrimSpace(id))
	require.NotEqual(t, "alice", id)
	require.Equal(t, map[string]any{"id": id, "name": "Alice", "nickname": "Al"}, alice)
	renamed := read("alice", jwt.MapClaims{"name": "New label", "nickname": " "})
	require.Equal(t, map[string]any{"id": id, "name": "New label"}, renamed)
	bob := read("bob", jwt.MapClaims{"scope": "members:read"})
	require.Len(t, bob, 1)
	require.NotEmpty(t, bob["id"])
	require.NotEqual(t, id, bob["id"])
}

func TestMCPWorkflowDiscovery(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		scope string
		extra []string
	}{
		{"", nil},
		{"repairs:contact repairs:photos", nil},
		{"repairs:request", []string{"prepare_repair_input", "create_repair", "update_repair_contact", "update_repair", "cancel_repair"}},
		{"repairs:work", []string{"accept_repair", "release_repair", "submit_repair_report", "get_repair_work"}},
		{"repairs:review", []string{"close_repair", "return_repair", "get_repair_work"}},
		{"repairs:work repairs:contact repairs:photos repairs:review", []string{"get_repair_contact", "manage_repair_photos", "add_repair_photo", "remove_repair_photo", "accept_repair", "release_repair", "submit_repair_report", "get_repair_work", "close_repair", "return_repair"}},
	} {
		s := f.connect(t, f.token(t, "connected", jwt.MapClaims{"scope": "events:read " + tc.scope}))
		list, err := s.ListTools(t.Context(), nil)
		require.NoError(t, err)
		var names []string
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
			switch tool.Name {
			case "get_profile", "get_my_access", "list_events", "list_my_events", "get_event", "get_repair_contact", "prepare_repair_input", "manage_repair_photos", "get_repair_work":
				require.True(t, tool.Annotations.ReadOnlyHint, tool.Name)
			default:
				require.False(t, tool.Annotations.ReadOnlyHint, tool.Name)
				require.True(t, tool.Annotations.IdempotentHint, tool.Name)
				require.Contains(t, tool.InputSchema.(object)["properties"], "requestId")
			}
			switch tool.Name {
			case "create_repair", "update_repair_contact", "add_repair_photo", "remove_repair_photo":
				require.Equal(t, []any{"app"}, tool.Meta["ui"].(object)["visibility"])
			}
		}
		require.ElementsMatch(t, append([]string{"get_profile", "get_my_access", "list_events", "list_my_events", "get_event"}, tc.extra...), names, tc.scope)
	}
}
