package mcpserver

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ConfigureProxy is called once at startup. Only verification and delivery use
// this client. Never consult ambient HTTP_PROXY, HTTPS_PROXY or NO_PROXY.
func (h *Webhooks) ConfigureProxy(raw, resolver string) error {
	if raw == "" && resolver == "" {
		return nil
	}
	proxy, err := url.Parse(raw)
	if err != nil || proxy.Scheme != "http" || proxy.Hostname() == "" || (proxy.Path != "" && proxy.Path != "/") || proxy.RawQuery != "" || proxy.ForceQuery || proxy.Fragment != "" || strings.Contains(raw, "#") {
		return errors.New("MCP_WEBHOOK_PROXY must be an HTTP proxy URL without a path, query or fragment")
	}
	if port := proxy.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return errors.New("invalid MCP_WEBHOOK_PROXY port")
		}
	}
	// Keep ALPN and the HTTP implementation in sync when cloning a transport
	// already used for DNS. Each callback uses a fresh, single-use tunnel.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	transport := &http.Transport{Protocols: protocols, Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16384}
	pinned := &proxyTransport{base: transport, lookup: net.DefaultResolver.LookupNetIP}
	if resolver != "" {
		// A literal bootstrap IP avoids depending on the very DNS server we're
		// replacing. Require a valid certificate for that IP and prohibit redirects.
		u, err := url.Parse(resolver)
		if err != nil || !validCallback(resolver) || u.RawQuery != "" || u.ForceQuery {
			return errors.New("MCP_WEBHOOK_DOH must be an HTTPS URL with a public IP and no query")
		}
		ip, err := netip.ParseAddr(u.Hostname())
		if err != nil || !publicAddress(ip) {
			return errors.New("MCP_WEBHOOK_DOH requires a public bootstrap IP")
		}
		pinned.lookup = dnsJSON(transport, resolver)
	}
	h.client.Transport = pinned
	h.client.Timeout = 12 * time.Second
	return nil
}

type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)
type proxyTransport struct {
	base   *http.Transport
	lookup lookupFunc
}

// A normal proxy transport sends the hostname in CONNECT, giving the proxy
// a second opportunity to resolve it. Instead pin the CONNECT authority to
// the validated address, while keeping the original HTTP Host and TLS name.
func (p *proxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !validCallback(req.URL.String()) {
		return nil, errors.New("invalid webhook destination")
	}
	host := req.URL.Hostname()
	ip, err := netip.ParseAddr(host)
	if err != nil {
		ips, err := p.lookup(req.Context(), "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("webhook DNS lookup failed")
		}
		for _, candidate := range ips {
			if !publicAddress(candidate) {
				return nil, errors.New("non-public callback address")
			}
		}
		ip = ips[0]
	}
	if !publicAddress(ip) {
		return nil, errors.New("non-public callback address")
	}
	pinned := req.Clone(req.Context())
	pinned.Host = req.URL.Host
	pinned.URL.Host = net.JoinHostPort(ip.Unmap().String(), "443")
	tr := p.base.Clone()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.ServerName = host
	return tr.RoundTrip(pinned)
}

// The optional DNS JSON resolver serves IPv4-only proxy networks. The only
// callback information sent to the resolver is the hostname.
func dnsJSON(transport http.RoundTripper, endpoint string) lookupFunc {
	return func(ctx context.Context, _, host string) ([]netip.Addr, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?name="+url.QueryEscape(host)+"&type=A", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := transport.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		var answer struct {
			Status *int
			Answer []struct {
				Type int
				Data string
			}
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
		if err != nil || len(data) > 65536 || resp.StatusCode != http.StatusOK || json.Unmarshal(data, &answer) != nil || answer.Status == nil || *answer.Status != 0 {
			return nil, errors.New("webhook DNS response invalid")
		}
		var ips []netip.Addr
		for _, a := range answer.Answer {
			if a.Type != 1 {
				continue
			}
			ip, err := netip.ParseAddr(a.Data)
			if err != nil || !ip.Is4() {
				return nil, errors.New("invalid webhook DNS address")
			}
			ips = append(ips, ip)
		}
		return ips, nil
	}
}
