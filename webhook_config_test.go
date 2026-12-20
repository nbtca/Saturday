package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

func TestMCPWebhookProxyConfig(t *testing.T) {
	t.Cleanup(viper.Reset)
	proxy, err := webhookProxy()
	require.NoError(t, err)
	require.Empty(t, proxy)
	const endpoint = "http://proxy.example:17890"
	viper.Set("mcp.webhook_proxy", endpoint)
	proxy, err = webhookProxy()
	require.NoError(t, err)
	require.Equal(t, endpoint, proxy)
	path := filepath.Join(t.TempDir(), "secret")
	viper.Set("mcp.webhook_proxy_file", path)
	_, err = webhookProxy()
	require.ErrorContains(t, err, "only one")
	viper.Set("mcp.webhook_proxy", "")
	_, err = webhookProxy()
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, []byte(endpoint+"\n"), 0600))
	proxy, err = webhookProxy()
	require.NoError(t, err)
	require.Equal(t, endpoint, proxy)
}
