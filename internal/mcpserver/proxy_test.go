package mcpserver

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProxyConfiguration(t *testing.T) {
	for _, tc := range []struct{ proxy, resolver string }{
		{"https://proxy:80", ""}, {"http://user:password@proxy:0", ""}, {"http://user:password@proxy:bad", ""},
		{"http://proxy/path", ""}, {"http://proxy", "http://1.1.1.1/dns-query"},
		{"http://proxy", "https://127.0.0.1/dns-query"}, {"http://proxy", "https://resolver.example/dns-query"},
		{"", "https://1.1.1.1/dns-query"},
	} {
		h := &Webhooks{client: callbackClient()}
		err := h.ConfigureProxy(tc.proxy, tc.resolver)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "password")
	}
}

func TestProxyTunnel(t *testing.T) {
	var connects, delivered atomic.Int32
	receiver := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delivered.Add(1)
		if r.Host != "example.com" || r.TLS.ServerName != "example.com" || r.Header.Get("Proxy-Authorization") != "" || r.URL.RequestURI() != "/receive?test=1" {
			t.Error("callback identity changed or proxy credentials leaked")
		}
		if r.Header.Get("webhook-signature") == "" {
			t.Error("missing webhook signature")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	receiver.EnableHTTP2 = true
	receiver.StartTLS()
	defer receiver.Close()
	// The test proxy maps one exact public CONNECT authority to the local TLS fixture.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connects.Add(1)
		if r.Method != "CONNECT" || r.Host != "8.8.8.8:443" || r.Header.Get("Proxy-Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("user:pass")) {
			t.Error("unexpected proxy request")
			w.WriteHeader(407)
			return
		}
		upstream, err := net.Dial("tcp", receiver.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer upstream.Close()
		client, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer client.Close()
		fmt.Fprint(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go io.Copy(upstream, client)
		io.Copy(client, upstream)
	}))
	defer proxy.Close()
	h := &Webhooks{client: callbackClient()}
	require.NoError(t, h.ConfigureProxy(strings.Replace(proxy.URL, "://", "://user:pass@", 1), "https://1.1.1.1/dns-query"))
	tr := h.client.Transport.(*proxyTransport)
	tr.base.TLSClientConfig = receiver.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.base.TLSClientConfig.NextProtos = nil
	var lookups atomic.Int32
	tr.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		ips := []netip.Addr{netip.MustParseAddr("8.8.8.8")}
		if lookups.Add(1) == 2 {
			ips = append(ips, netip.MustParseAddr("127.0.0.1"))
		}
		return ips, nil
	}
	d := destination{URL: "https://example.com/receive?test=1", Key: make([]byte, 32)}
	send := func() int {
		code, _ := h.post(t.Context(), d, "sub", "event", []byte("{}"), "")
		return code
	}
	require.Equal(t, 204, send())
	require.Zero(t, send(), "a mixed public/private DNS answer must fail before CONNECT")
	require.EqualValues(t, 1, connects.Load())
	d.URL = "https://other.invalid/"
	require.Zero(t, send(), "TLS must reject a different hostname")
	require.EqualValues(t, 2, connects.Load())
	require.EqualValues(t, 1, delivered.Load())
}

type resolverStub func(*http.Request) (*http.Response, error)

func (fn resolverStub) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestProxyDNS(t *testing.T) {
	stub := resolverStub(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://1.1.1.1/dns-query?name=example.com&type=A", r.URL.String())
		require.Equal(t, "application/dns-json", r.Header.Get("Accept"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Status":0,"Answer":[{"type":5,"data":"alias.example.com."},{"type":1,"data":"8.8.8.8"}]}`))}, nil
	})
	ips, err := dnsJSON(stub, "https://1.1.1.1/dns-query")(t.Context(), "ip", "example.com")
	require.NoError(t, err)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("8.8.8.8")}, ips)
}
