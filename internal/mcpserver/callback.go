package mcpserver

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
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

// IsGlobalUnicast alone includes private, documentation, benchmarking and
// translation ranges. Only accept ordinary public IPv4 and allocated IPv6.
var specialNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}
var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || ip.Is6() && !globalIPv6.Contains(ip) {
		return false
	}
	for _, block := range specialNetworks {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

func validCallback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Contains(raw, "#") || strings.Contains(u.Host, "%") {
		return false
	}
	if u.Port() != "" && u.Port() != "443" {
		return false
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return publicAddress(ip)
	}
	return true
}

func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicAddress(ip) {
			return nil, errors.New("non-public callback address")
		}
	}
	// Dial numeric addresses directly so a second DNS lookup cannot change
	// the destination. net/http retains the original host for TLS and SNI.
	var dialer net.Dialer
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("callback unavailable")
}

func callbackClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DialContext: dialPublic, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16384},
	}
}

type destination struct {
	URL         string
	Key         []byte
	Previous    []byte `json:",omitempty"`
	RotateUntil time.Time
}

func signature(key []byte, id, stamp string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + stamp + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// Return only a coarse error category. Callback URLs, responses and signing
// material must never appear in errors, metrics or request logs.
func (h *Webhooks) post(ctx context.Context, d destination, subscription, id string, body []byte, challenge string) (int, string) {
	if !validCallback(d.URL) {
		return 0, "challenge_failed"
	}
	if len(body) > 256<<10 {
		return 413, "http_4xx"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(body))
	if err != nil {
		return 0, "challenge_failed"
	}
	now := time.Now()
	stamp := strconv.FormatInt(now.Unix(), 10)
	sig := signature(d.Key, id, stamp, body)
	if len(d.Previous) > 0 && now.Before(d.RotateUntil) {
		sig += " " + signature(d.Previous, id, stamp, body)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", stamp)
	req.Header.Set("webhook-signature", sig)
	req.Header.Set("X-MCP-Subscription-Id", subscription)
	resp, err := h.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, "timeout"
		}
		return 0, "connection_refused"
	}
	defer resp.Body.Close()
	code := resp.StatusCode
	switch {
	case code >= 500:
		return code, "http_5xx"
	case code >= 400:
		return code, "http_4xx"
	case code < 200 || code >= 300:
		return code, "challenge_failed"
	}
	if challenge != "" {
		var echo struct {
			Challenge string `json:"challenge"`
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		if err != nil || len(data) > 4096 || json.Unmarshal(data, &echo) != nil || subtle.ConstantTimeCompare([]byte(challenge), []byte(echo.Challenge)) != 1 {
			return code, "challenge_failed"
		}
	}
	return code, ""
}

func (h *Webhooks) verifyCallback(ctx context.Context, d destination, id string) string {
	challenge := rand.Text()
	body, _ := json.Marshal(map[string]string{"type": "verification", "challenge": challenge})
	_, reason := h.post(ctx, d, id, "msg_verification_"+rand.Text(), body, challenge)
	return reason
}
