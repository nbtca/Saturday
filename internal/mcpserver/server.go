// Package mcpserver exposes the read-only Saturday tools over Streamable HTTP.
package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const (
	metadataPath = "/.well-known/oauth-protected-resource/mcp"
	eventsScope  = "events:read"
	membersScope = "members:read"
)

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && u.User == nil && raw == u.Scheme+"://"+u.Host &&
		(u.Scheme == "https" || (u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname())))
}

func Mount(r chi.Router, origin, logto string) error {
	origin = strings.TrimSuffix(origin, "/")
	logto = strings.TrimSuffix(logto, "/")
	if !validOrigin(origin) || !validOrigin(logto) {
		return errors.New("MCP_ORIGIN and LOGTO_ENDPOINT must be HTTPS origins (HTTP allowed on loopback)")
	}
	resource, issuer := origin+"/mcp", logto+"/oidc"
	r.Handle(metadataPath, auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               resource,
		AuthorizationServers:   []string{issuer},
		ScopesSupported:        []string{eventsScope, membersScope},
		BearerMethodsSupported: []string{"header"},
	}))
	// Build the schemas once. Each request sees only its authorized tools.
	servers := map[permissions]*mcp.Server{}
	for _, p := range []permissions{{events: true}, {members: true}, {events: true, members: true}} {
		s := mcp.NewServer(&mcp.Implementation{Name: "saturday", Version: "1.0.0"}, nil)
		if p.events {
			registerEvents(s)
		}
		if p.members {
			registerMembers(s)
		}
		servers[p] = s
	}
	transport := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return servers[grants(auth.TokenInfoFromContext(r.Context()).Scopes)]
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	requireToken := auth.RequireBearerToken(verifier(issuer, resource), &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: origin + metadataPath,
	})
	protected := requireToken(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if grants(auth.TokenInfoFromContext(r.Context()).Scopes) == (permissions{}) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", resource_metadata="`+origin+metadataPath+`"`)
			http.Error(w, "missing MCP read scope", http.StatusForbidden)
			return
		}
		transport.ServeHTTP(w, r)
	}))
	r.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if origins := r.Header.Values("Origin"); len(origins) > 0 && (len(origins) != 1 || origins[0] != origin) {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		protected.ServeHTTP(w, r)
	})
	return nil
}

type permissions struct{ events, members bool }

func grants(scopes []string) permissions {
	return permissions{slices.Contains(scopes, eventsScope), slices.Contains(scopes, membersScope)}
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
			Scope string   `json:"scope"`
			Roles []string `json:"saturday_roles"`
		}
		if token.Claims(&claims) != nil || claims.Roles == nil {
			return nil, auth.ErrInvalidToken
		}
		scopes := strings.Fields(claims.Scope)

		role := "client"
		if slices.Contains(claims.Roles, "Repair Admin") {
			role = "admin"
		} else if slices.Contains(claims.Roles, "Repair Member") {
			role = "member"
		}
		return &auth.TokenInfo{UserID: token.Subject, Expiration: token.Expiry, Scopes: scopes, Extra: map[string]any{"role": role}}, nil
	}
}
