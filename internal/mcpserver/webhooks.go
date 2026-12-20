package mcpserver

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/repo"
	"golang.org/x/time/rate"
)

type Webhooks struct {
	client       *http.Client
	cipher       cipher.AEAD
	verification *rate.Limiter
}

func NewWebhooks(encoded string) (*Webhooks, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("MCP_WEBHOOK_KEY must be a base64-encoded 32-byte key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Webhooks{client: callbackClient(), cipher: aead, verification: rate.NewLimiter(2, 10)}, nil
}

type delivery struct {
	Mode   string `json:"mode"`
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type subscriptionParams struct {
	eventParams
	Delivery delivery `json:"delivery"`
	TTL      *int64   `json:"ttlMs"`
}

type subscribed struct {
	mcp.ResultBase
	ResultType    string    `json:"resultType"`
	ID            string    `json:"id"`
	RefreshBefore time.Time `json:"refreshBefore"`
	Cursor        string    `json:"cursor"`
	Truncated     bool      `json:"truncated"`
}
type unsubscribed struct {
	mcp.ResultBase
	ResultType string `json:"resultType"`
}

func digest(value []byte) string {
	sum := sha256.Sum256(value)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// The validated filter is a fixed struct, so argument order and omitted
// empty argument objects cannot change the subscription identity.
func (p *subscriptionParams) subscription(ctx context.Context) (*repo.Subscription, error) {
	if p == nil || p.Delivery.Mode != "webhook" || !validCallback(p.Delivery.URL) {
		return nil, invalidSubscription
	}
	f, err := p.filter()
	if err != nil {
		return nil, err
	}
	info := auth.TokenInfoFromContext(ctx)
	if info == nil || !grants(info.Scopes).events {
		return nil, auth.ErrInvalidToken
	}
	owner, ok := info.Extra["profile"].(connectedProfile)
	if !ok || owner.ID == "" {
		return nil, auth.ErrInvalidToken
	}
	endpoint := digest([]byte(p.Delivery.URL))
	identity, _ := json.Marshal([]any{owner.ID, endpoint, f})
	return &repo.Subscription{ID: "sub_" + digest(identity), OwnerID: owner.ID, EndpointHash: endpoint, RepairFilter: f, ExpiresAt: info.Expiration}, nil
}

func (h *Webhooks) subscribe(ctx context.Context, _ *mcp.ServerSession, p *subscriptionParams) (result *subscribed, err error) {
	// Keep diagnostics independent of user data. Never log request bodies,
	// arguments, URLs, signing material or raw database and transport errors.
	start := time.Now()
	stage, event := "validate", "unknown"
	verification, status := "none", 0
	defer func() {
		outcome := "failed"
		if err == nil && result != nil {
			outcome = "saved"
		}
		log.Printf("MCP events/subscribe event=%s stage=%s outcome=%s verification=%s callback_http=%d elapsed_ms=%d",
			event, stage, outcome, verification, status, time.Since(start).Milliseconds())
	}()
	s, err := p.subscription(ctx)
	if err != nil {
		return nil, err
	}
	if err = bindFeed(ctx, &s.RepairFilter); err != nil {
		return nil, err
	}
	event = s.Name
	stage = "secret"
	if len(p.Delivery.Secret) > len("whsec_")+base64.StdEncoding.EncodedLen(64) {
		return nil, invalidSubscription
	}
	encoded, ok := strings.CutPrefix(p.Delivery.Secret, "whsec_")
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if !ok || err != nil || len(key) < 24 || len(key) > 64 || base64.StdEncoding.EncodeToString(key) != encoded {
		return nil, invalidSubscription
	}
	stage = "ttl"
	ttl := int64(time.Hour / time.Millisecond)
	if p.TTL != nil {
		if *p.TTL <= 0 {
			return nil, invalidSubscription
		}
		ttl = min(ttl, *p.TTL)
	}
	// Logto JWT grants remain authoritative until expiry. Never extend one
	// through a webhook. Every refresh requires fresh authenticated access.
	if expiry := time.Now().Add(time.Duration(ttl) * time.Millisecond); expiry.Before(s.ExpiresAt) {
		s.ExpiresAt = expiry
	}
	stage = "journal"
	head, err := repo.LatestRepairPosition(ctx)
	if err != nil {
		return nil, feedUnavailable
	}
	pos, truncated := feedStart(s.RepairFilter, p.Cursor, head)
	if p.MaxAgeMs != nil && pos < head && *p.MaxAgeMs < time.Now().UnixMilli() {
		floor := time.UnixMilli(time.Now().UnixMilli() - *p.MaxAgeMs)
		after, err := repo.RepairReplayFloor(ctx, pos, head, floor)
		if err != nil {
			return nil, feedUnavailable
		}
		if after > pos {
			pos = after
			truncated = true
		}
	}
	s.Position = pos
	d := destination{URL: p.Delivery.URL, Key: key}
	stage = "verification_cache"
	verified, err := repo.CallbackVerifiedAt(ctx, s.OwnerID, s.EndpointHash)
	if err != nil {
		return nil, feedUnavailable
	}
	verification = "cached"
	if time.Since(verified) > 10*time.Minute {
		stage, verification = "rate_limit", "none"
		if !h.verification.Allow() {
			return nil, &jsonrpc.Error{Code: -32025, Message: "callback verification rate exceeded"}
		}
		stage = "verify"
		status, verification = h.verifyCallback(ctx, d, s.ID)
		if verification != "" {
			data, _ := json.Marshal(map[string]string{"reason": verification})
			return nil, &jsonrpc.Error{Code: -32015, Message: "callback verification failed", Data: data}
		}
		verification = "passed"
		verified = time.Now()
	}
	stage = "expiry"
	s.VerifiedAt = verified
	if !s.ExpiresAt.After(time.Now()) {
		return nil, invalidSubscription
	}
	stage = "persist"
	err = repo.SaveSubscription(ctx, s, func(old []byte) ([]byte, error) {
		return h.seal(s.ID, d, old)
	})
	if errors.Is(err, repo.ErrSubscriptionLimit) {
		stage = "quota"
		return nil, &jsonrpc.Error{Code: -32025, Message: "subscription limit reached"}
	}
	if err != nil {
		return nil, feedUnavailable
	}
	return &subscribed{ResultType: "complete", ID: s.ID, RefreshBefore: s.ExpiresAt.UTC(), Cursor: feedCursor(s.RepairFilter, s.Position), Truncated: truncated && s.Position == pos}, nil
}

func (h *Webhooks) unsubscribe(ctx context.Context, _ *mcp.ServerSession, p *subscriptionParams) (*unsubscribed, error) {
	s, err := p.subscription(ctx)
	if err != nil {
		return nil, err
	}
	if err = repo.RemoveSubscription(ctx, s.ID, s.OwnerID); err != nil {
		return nil, feedUnavailable
	}
	return &unsubscribed{ResultType: "complete"}, nil
}

func (h *Webhooks) open(id string, sealed []byte) (destination, error) {
	var d destination
	raw, err := h.cipher.Open(nil, nil, sealed, []byte(id))
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(raw, &d)
	return d, err
}

func (h *Webhooks) seal(id string, d destination, old []byte) ([]byte, error) {
	if len(old) > 0 {
		prev, err := h.open(id, old)
		if err != nil {
			return nil, err
		}
		if !hmac.Equal(d.Key, prev.Key) {
			d.Previous = prev.Key
			d.RotateUntil = time.Now().Add(5 * time.Minute)
		} else if time.Now().Before(prev.RotateUntil) {
			d.Previous = prev.Previous
			d.RotateUntil = prev.RotateUntil
		}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return h.cipher.Seal(nil, nil, raw, []byte(id)), nil
}
