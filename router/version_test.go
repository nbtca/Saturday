package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRESTVersions(t *testing.T) {
	r := SetupRouter()
	get := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, 200, w.Code, path)
		return w.Body.String()
	}
	require.JSONEq(t, get("/openapi.json"), get("/v2/openapi.json"))
	require.Equal(t, get("/docs"), get("/v2/docs"))
	for _, pair := range [][3]string{
		{"Event", "member", "assignee"}, {"Member", "memberId", "userId"}, {"PublicMember", "profile", "bio"}, {"PublicEvent", "clientId", "availableActions"},
	} {
		var legacy, current struct{ Properties map[string]json.RawMessage }
		require.NoError(t, json.Unmarshal([]byte(get("/v2/schemas/"+pair[0]+".json")), &legacy))
		require.NoError(t, json.Unmarshal([]byte(get("/v3/schemas/"+pair[0]+".json")), &current))
		require.Contains(t, legacy.Properties, pair[1])
		require.NotContains(t, legacy.Properties, pair[2])
		require.Contains(t, current.Properties, pair[2])
		require.NotContains(t, current.Properties, pair[1])
	}

	for _, v := range []struct{ prefix, version string }{{"/v2", "2.0.0"}, {"/v3", "3.0.0-preview.1"}} {
		t.Run(v.prefix, func(t *testing.T) {
			var spec struct {
				Info    struct{ Version string }
				Servers []struct{ URL string }
				Paths   map[string]json.RawMessage
			}
			require.NoError(t, json.Unmarshal([]byte(get(v.prefix+"/openapi.json")), &spec))
			require.Equal(t, v.version, spec.Info.Version)
			require.Equal(t, "https://api.nbtca.space"+v.prefix, spec.Servers[0].URL)
			require.Equal(t, "http://localhost:4000"+v.prefix, spec.Servers[1].URL)
			for _, p := range []string{"/events", "/member", "/client/event", "/member/events/{EventId}/photos"} {
				require.Contains(t, spec.Paths, p)
				require.NotContains(t, spec.Paths, v.prefix+p)
			}
			require.Contains(t, get(v.prefix+"/openapi.yaml"), v.version)
			page := get(v.prefix + "/docs")
			require.Contains(t, page, "Saturday API "+v.prefix[1:]+" reference")
			require.Contains(t, page, `apiDescriptionUrl="openapi.json"`)
			require.Contains(t, page, `href="`+v.prefix+`/docs" aria-current="page"`)
			require.Contains(t, get(v.prefix+"/ping"), v.prefix+"/schemas/PingResponse.json")
			require.Contains(t, get(v.prefix+"/schemas/PingResponse.json"), "message")
			require.Contains(t, get(v.prefix+"/schemas/Event.json"), `"$ref":"PublicMember.json"`)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, v.prefix+"/member", nil))
			require.Equal(t, 401, w.Code)
		})
	}
	for _, tc := range []struct{ method, path string }{
		{"GET", "/v2/me"}, {"GET", "/v2/events/1/contact"}, {"GET", "/v4/events"}, {"GET", "/v2/v3/ping"}, {"GET", "/v3/v2/ping"},
		{"POST", "/v2/webhook"}, {"POST", "/v3/mcp"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, 404, w.Code, tc.path)
	}
}
