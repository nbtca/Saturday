package mcpserver

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/nbtca/saturday/repo"
	"github.com/stretchr/testify/require"
)

func TestCallbackRestrictions(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://example.com:1234", "https://user@example.com", "https://127.0.0.1", "https://[::ffff:192.168.1.1]", "https://[fe80::1%25en0]", "https://example.com/#test"} {
		require.False(t, validCallback(raw), raw)
	}
	for _, ip := range []string{"::1", "::", "fd00::1", "2001:db8::1", "64:ff9b::a00:1", "100.64.1.1", "0.0.0.0", "169.254.169.254", "172.20.4.4", "192.0.2.1", "255.255.255.255", "198.18.1.1"} {
		require.False(t, publicAddress(netip.MustParseAddr(ip)), ip)
	}
	require.True(t, publicAddress(netip.MustParseAddr("8.8.8.8")))
	require.True(t, publicAddress(netip.MustParseAddr("2606:4700:4700::1111")))
	_, err := dialPublic(t.Context(), "tcp", "127.0.0.1:443")
	require.ErrorContains(t, err, "non-public")
	_, err = NewWebhooks("invalid")
	require.Error(t, err)
}

func hookContext(t *testing.T, owner string) context.Context {
	t.Helper()
	verify := func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{UserID: owner, Expiration: time.Now().Add(30 * time.Minute), Scopes: []string{eventsScope}, Extra: map[string]any{"profile": connectedProfile{ID: owner}}}, nil
	}
	var ctx context.Context
	handler := auth.RequireBearerToken(verify, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() }))
	r := httptest.NewRequestWithContext(t.Context(), "POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer test")
	handler.ServeHTTP(httptest.NewRecorder(), r)
	require.NotNil(t, ctx)
	return ctx
}

func TestWebhookLifecycle(t *testing.T) {
	dsn := os.Getenv("MCP_TEST_DB")
	if dsn == "" {
		t.Skip("run scripts/test-mcp.sh for disposable PostgreSQL")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "postgres", u.Scheme)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/saturday_mcp_test", u.Path)
	db, err := sqlx.Connect("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	repo.SetDB(db)
	ctx := hookContext(t, "alice")
	other := hookContext(t, "bob")
	key := bytes.Repeat([]byte{1}, 32)
	replacement := bytes.Repeat([]byte{2}, 32)
	type message struct {
		header http.Header
		body   []byte
	}
	messages := make(chan message, 20)
	var response atomic.Int32
	response.Store(200)
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		messages <- message{r.Header.Clone(), body}
		var verification struct {
			Challenge string `json:"challenge"`
		}
		json.Unmarshal(body, &verification)
		if r.URL.Path == "/bad" {
			verification.Challenge = "wrong"
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://example.com/target", 307)
			return
		}
		w.WriteHeader(int(response.Load()))
		if verification.Challenge != "" {
			json.NewEncoder(w).Encode(map[string]string{"challenge": verification.Challenge})
		}
	}))
	defer receiver.Close()
	// Only this test transport can dial the loopback TLS fixture. Keep the
	// hostname and normal certificate verification, timeouts and redirect policy.
	makeHooks := func() *Webhooks {
		h, err := NewWebhooks(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
		require.NoError(t, err)
		tr := receiver.Client().Transport.(*http.Transport).Clone()
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, receiver.Listener.Addr().String())
		}
		tr.DisableKeepAlives = true
		h.client.Transport = tr
		return h
	}
	h := makeHooks()
	receive := func(keys ...[]byte) message {
		t.Helper()
		select {
		case m := <-messages:
			stamp, id := m.header.Get("webhook-timestamp"), m.header.Get("webhook-id")
			require.NotEmpty(t, id)
			require.NotEmpty(t, stamp)
			var signatures []string
			for _, k := range keys {
				mac := hmac.New(sha256.New, k)
				mac.Write([]byte(id + "." + stamp + "."))
				mac.Write(m.body)
				signatures = append(signatures, "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			}
			require.Equal(t, strings.Join(signatures, " "), m.header.Get("webhook-signature"))
			return m
		case <-time.After(time.Second):
			t.Fatal("missing webhook")
			return message{}
		}
	}
	p := &subscriptionParams{eventParams: eventParams{Name: assigned, Arguments: map[string]json.RawMessage{"assigneeId": json.RawMessage(`"10000000-0000-4000-8000-000000000001"`)}},
		Delivery: delivery{Mode: "webhook", URL: "https://example.com/repairs", Secret: "whsec_" + base64.StdEncoding.EncodeToString(key)}}
	var diagnostics bytes.Buffer
	original := log.Writer()
	log.SetOutput(&diagnostics)
	defer log.SetOutput(original)
	bad := *p
	bad.Delivery.Secret = "whsec_YWJj"
	_, err = h.subscribe(ctx, nil, &bad)
	require.ErrorIs(t, err, invalidSubscription)
	for _, path := range []string{"/bad", "/redirect"} {
		bad.Delivery = p.Delivery
		bad.Delivery.URL = "https://example.com" + path
		_, err = h.subscribe(ctx, nil, &bad)
		var failure *jsonrpc.Error
		require.ErrorAs(t, err, &failure)
		require.EqualValues(t, -32015, failure.Code)
		receive(key)
		require.Empty(t, messages)
	}
	first, err := h.subscribe(ctx, nil, p)
	require.NoError(t, err)
	log.SetOutput(original)
	require.Contains(t, diagnostics.String(), "stage=secret outcome=failed")
	require.Contains(t, diagnostics.String(), "stage=verify outcome=failed verification=challenge_failed callback_http=200")
	require.Contains(t, diagnostics.String(), "stage=persist outcome=saved verification=passed")
	require.NotContains(t, diagnostics.String(), "example.com")
	require.NotContains(t, diagnostics.String(), "whsec_")
	require.NotContains(t, diagnostics.String(), p.Delivery.Secret)
	m := receive(key)
	require.Equal(t, first.ID, m.header.Get("X-MCP-Subscription-Id"))
	require.Contains(t, string(m.body), `"type":"verification"`)
	require.False(t, first.RefreshBefore.After(auth.TokenInfoFromContext(ctx).Expiration))
	var sealed []byte
	require.NoError(t, db.Get(&sealed, "SELECT credentials FROM repair_subscription WHERE id=$1", first.ID))
	require.NotContains(t, string(sealed), p.Delivery.URL)
	require.NotContains(t, string(sealed), base64.StdEncoding.EncodeToString(key))
	_, err = h.open("another-subscription", sealed)
	require.Error(t, err)
	exec := func(query string) {
		t.Helper()
		_, err := db.Exec(query)
		require.NoError(t, err)
	}
	exec("UPDATE user_role SET role_id=2 WHERE user_id=account_for('alex'); UPDATE member_profile SET deleted_at=NULL,deleted_by=NULL,visibility='public' WHERE user_id=account_for('alex')")
	exec(`INSERT INTO event(number,requester_id,model,assignee_id,problem,phone,gmt_create,gmt_modified)
 VALUES (100,(SELECT user_id FROM client_profile WHERE client_id=1),'Laptop',member_uuid('1000000002'),'untrusted','5551234',now(),now());
 UPDATE event SET assignee_id=member_uuid('1000000001') WHERE number=100`)
	p.Delivery.Secret = "whsec_" + base64.StdEncoding.EncodeToString(replacement)
	p.TTL = new(int64(60000))
	refreshed, err := h.subscribe(ctx, nil, p)
	require.NoError(t, err)
	require.Equal(t, first.ID, refreshed.ID)
	require.Equal(t, first.Cursor, refreshed.Cursor)
	require.True(t, refreshed.RefreshBefore.Before(time.Now().Add(61*time.Second)))
	require.Empty(t, messages)
	p.Delivery.Secret = ""
	_, err = h.unsubscribe(other, nil, p)
	require.NoError(t, err)
	dispatch := func(want bool) {
		t.Helper()
		worked, err := h.dispatch(ctx)
		require.NoError(t, err)
		require.Equal(t, want, worked)
	}
	// Another worker cannot steal an active lease. An expired lease can be reclaimed.
	claim, err := repo.ClaimSubscription(ctx, "test-lease")
	require.NoError(t, err)
	require.NotNil(t, claim)
	dispatch(false)
	exec("UPDATE repair_subscription SET next_attempt=now()")
	response.Store(503)
	dispatch(true)
	claim.Position = 99999
	require.NoError(t, repo.FinishDelivery(ctx, claim, 0))
	event := receive(replacement, key)
	require.Equal(t, first.ID, event.header.Get("X-MCP-Subscription-Id"))
	var payload occurrence
	require.NoError(t, json.Unmarshal(event.body, &payload))
	require.Equal(t, assigned, payload.Name)
	require.Equal(t, first.Cursor, payload.Cursor)
	require.Equal(t, event.header.Get("webhook-id"), payload.ID)
	require.Equal(t, map[string]any{"eventId": float64(100), "assigneeId": "10000000-0000-4000-8000-000000000001"}, payload.Data)
	dispatch(false)
	h = makeHooks() // Simulate restart during retry.
	response.Store(200)
	exec("UPDATE repair_subscription SET next_attempt=now()")
	dispatch(true)
	retry := receive(replacement, key)
	require.Equal(t, event.body, retry.body)
	dispatch(false)
	for range 2 {
		_, err = h.unsubscribe(ctx, nil, p)
		require.NoError(t, err)
	}
	exec("UPDATE event SET assignee_id=member_uuid('1000000002') WHERE number=100")
	dispatch(false)
	p.Cursor = &first.Cursor
	p.Delivery.Secret = "whsec_" + base64.StdEncoding.EncodeToString(key)
	replay, err := h.subscribe(ctx, nil, p)
	require.NoError(t, err)
	require.Equal(t, first.ID, replay.ID)
	receive(key)
	response.Store(410)
	dispatch(true)
	require.Equal(t, payload.ID, receive(key).header.Get("webhook-id"))
	var count int
	require.NoError(t, db.Get(&count, "SELECT count(*) FROM repair_subscription"))
	require.Zero(t, count)
	p.Name = statusChanged
	p.Arguments = nil
	p.Cursor = nil
	response.Store(200)
	_, err = h.subscribe(ctx, nil, p)
	require.NoError(t, err)
	receive(key)
	exec("UPDATE event SET status='accepted' WHERE number=100")
	response.Store(413)
	dispatch(true)
	require.Contains(t, string(receive(key).body), `"status":"accepted"`)
	dispatch(false)
	_, err = h.unsubscribe(ctx, nil, p)
	require.NoError(t, err)
	response.Store(200)
	p.Name = created
	p.Cursor = &first.Cursor
	p.Arguments = nil
	_, err = h.subscribe(ctx, nil, p)
	require.NoError(t, err)
	receive(key)
	dispatch(true)
	require.Contains(t, string(receive(key).body), `"name":"repair.created"`)
	exec("UPDATE repair_subscription SET expires_at=now()-interval '1 minute'; UPDATE repair_subscription SET position=0")
	dispatch(false)
	require.Empty(t, messages)
	require.NoError(t, repo.DeleteExpiredSubscriptions(ctx))
}
