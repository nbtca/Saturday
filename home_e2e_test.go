package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nbtca/saturday/router"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

// Run the real Home UI against the same isolated HTTP API and PostgreSQL
// fixtures as TestMCPPostgres. Only the external Logto provider is stubbed.
func testHome(t *testing.T) {
	home := os.Getenv("HOME_E2E_DIR")
	if home == "" {
		t.Skip("set HOME_E2E_DIR to a Home worktree with dependencies installed")
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oidc/me" || r.Header.Get("Authorization") != "Bearer home-fixture" {
			http.Error(w, "unauthorized", 401)
			return
		}
		io.WriteString(w, `{"sub":"alex","roles":["Repair Member"]}`)
	}))
	defer provider.Close()
	previous := viper.GetString("logto.endpoint")
	viper.Set("logto.endpoint", provider.URL)
	defer viper.Set("logto.endpoint", previous)
	handler := router.SetupRouter()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v3/") {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer api.Close()
	root, err := filepath.Abs("scripts/test-home.sh")
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), "sh", root)
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "SATURDAY_DEV_ORIGIN="+api.URL)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	t.Log(string(output))
}
