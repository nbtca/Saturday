// Package mcpserver exposes the Saturday tools over Streamable HTTP.
package mcpserver

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const (
	metadataPath   = "/.well-known/oauth-protected-resource"
	eventsScope    = "events:read"
	allEventsScope = "events:read:all"
	writeScope     = "events:write"
	adminScope     = "events:admin"
	contactScope   = "events:contact"
	membersScope   = "members:read"
)

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && u.User == nil && raw == u.Scheme+"://"+u.Host &&
		(u.Scheme == "https" || (u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname())))
}

func Mount(r chi.Router, origin, logto string, hooks *Webhooks) error {
	origin = strings.TrimSuffix(origin, "/")
	logto = strings.TrimSuffix(logto, "/")
	if !validOrigin(origin) || !validOrigin(logto) {
		return errors.New("MCP_ORIGIN and LOGTO_ENDPOINT must be HTTPS origins (HTTP allowed on loopback)")
	}
	// The API origin is the shared OAuth resource. /mcp is its transport path.
	issuer := logto + "/oidc"
	r.Handle(metadataPath, auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               origin,
		AuthorizationServers:   []string{issuer},
		ScopesSupported:        []string{eventsScope, writeScope, adminScope, contactScope, membersScope},
		BearerMethodsSupported: []string{"header"},
	}))
	// Cache by bounded grant combinations, never by principal or raw scope strings.
	var mu sync.Mutex
	servers := map[permissions]http.Handler{}
	serverFor := func(p permissions) (http.Handler, error) {
		mu.Lock()
		defer mu.Unlock()
		if s := servers[p]; s != nil {
			return s, nil
		}
		caps := &mcp.ServerCapabilities{}
		if p.events {
			caps.AddExtension("io.modelcontextprotocol/events", nil)
		}
		s := mcp.NewServer(&mcp.Implementation{
			Name: "saturday", Version: "1.3.0",
			Icons: []mcp.Icon{{Source: iconURI, MIMEType: "image/png", Sizes: []string{"64x64"}}},
		}, &mcp.ServerOptions{Capabilities: caps})
		registerProfile(s)
		if p.events {
			registerEvents(s)
			registerRepairs(s, p, origin)
			registerApp(s, origin)
			if err := mcp.AddReceivingCustomMethod(s, "events/list", hooks.listTypes); err != nil {
				return nil, err
			}
			if err := mcp.AddReceivingCustomMethod(s, "events/poll", poll); err != nil {
				return nil, err
			}
			if hooks != nil {
				if err := mcp.AddReceivingCustomMethod(s, "events/subscribe", hooks.subscribe); err != nil {
					return nil, err
				}
				if err := mcp.AddReceivingCustomMethod(s, "events/unsubscribe", hooks.unsubscribe); err != nil {
					return nil, err
				}
			}
		}
		if p.members {
			registerMembers(s)
		}
		transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 7 << 20})
		servers[p] = transport
		return transport, nil
	}
	// Clients may otherwise request every advertised scope, including write and admin.
	challenge := `resource_metadata="` + origin + metadataPath + `", scope="` + eventsScope + " " + membersScope + `"`
	requireToken := auth.RequireBearerToken(verifier(issuer, origin), &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: origin + metadataPath,
	})
	protected := requireToken(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := grants(auth.TokenInfoFromContext(r.Context()).Scopes)
		if p == (permissions{}) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", `+challenge)
			http.Error(w, "missing MCP read scope", http.StatusForbidden)
			return
		}
		// Only cache the effective tool set. Account links stay request-local.
		if p.write || p.admin || p.contact {
			a, err := myAccess(r.Context())
			if err != nil {
				http.Error(w, "repair access unavailable", http.StatusServiceUnavailable)
				return
			}
			p.work, p.admin, p.contact = a.Work, a.Review, a.Contact
			r = r.WithContext(context.WithValue(r.Context(), accessKey{}, a))
		}
		transport, err := serverFor(p)
		if err != nil {
			http.Error(w, "MCP server unavailable", http.StatusInternalServerError)
			return
		}
		serveEvents(w, r, transport, p.events && hooks != nil)
	}))
	r.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		// Account for transport or authorization failures before SDK dispatch.
		switch method := r.Header.Get("Mcp-Method"); method {
		case "events/subscribe", "events/unsubscribe", "events/list":
			response := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			w = response
			defer func() {
				log.Printf("MCP %s http=%d webhooks=%t name_header=%t", method, response.Status(), hooks != nil, r.Header.Get("Mcp-Name") != "")
			}()
		}
		if origins := r.Header.Values("Origin"); len(origins) > 0 && (len(origins) != 1 || origins[0] != origin) {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", "Bearer "+challenge)
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		protected.ServeHTTP(w, r)
	})
	return nil
}

type permissions struct{ events, members, write, work, admin, contact bool }

func grants(scopes []string) permissions {
	// Legacy read-all still supplies event read access, never admin authority.
	events := slices.Contains(scopes, eventsScope) || slices.Contains(scopes, allEventsScope)
	return permissions{
		events:  events,
		members: slices.Contains(scopes, membersScope),
		write:   events && slices.Contains(scopes, writeScope),
		admin:   events && slices.Contains(scopes, adminScope),
		contact: events && slices.Contains(scopes, contactScope),
	}
}

func verifier(issuer, resource string) auth.TokenVerifier {
	ctx := oidc.ClientContext(context.Background(), &http.Client{Timeout: 5 * time.Second})
	keys := oidc.NewRemoteKeySet(ctx, issuer+"/jwks")
	// Use the JWT verifier for signature, issuer, audience and time checks.
	// Logto ID tokens target the OAuth client, never this API resource.
	verify := oidc.NewVerifier(issuer, keys, &oidc.Config{
		ClientID:             resource,
		SupportedSigningAlgs: []string{"RS256", "ES256", "ES384", "EdDSA"},
	})
	return func(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		token, err := verify.Verify(ctx, raw)
		if err != nil || strings.TrimSpace(token.Subject) == "" || len(token.Audience) != 1 {
			return nil, auth.ErrInvalidToken
		}
		var claims struct {
			Scope    string `json:"scope"`
			Name     string `json:"name"`
			Nickname string `json:"nickname"`
		}
		if token.Claims(&claims) != nil {
			return nil, auth.ErrInvalidToken
		}
		scopes := strings.Fields(claims.Scope)

		return &auth.TokenInfo{UserID: token.Subject, Expiration: token.Expiry, Scopes: scopes, Extra: map[string]any{
			"profile": connectedProfile{
				ID:       profileID(issuer, token.Subject),
				Name:     strings.TrimSpace(claims.Name),
				Nickname: strings.TrimSpace(claims.Nickname),
			},
		}}, nil
	}
}
