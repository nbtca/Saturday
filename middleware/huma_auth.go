package middleware

import (
	"context"
	"errors"
	"github.com/nbtca/saturday/repo"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/service"
	"github.com/nbtca/saturday/util"
)

// AuthContextKey is the key for storing auth context in the request context
type AuthContextKey struct{}

// GetAuthContextKey returns the auth context key for testing purposes
func GetAuthContextKey() AuthContextKey {
	return AuthContextKey{}
}

// HumaAuthMiddleware provides authentication middleware for Huma v2
func HumaAuthMiddleware(ctx huma.Context, next func(huma.Context)) {
	// Get Authorization header
	authHeader := ctx.Header("Authorization")
	ctx.SetHeader("Vary", "Authorization")
	if authHeader != "" {
		ctx.SetHeader("Cache-Control", "private, no-store")
	}
	if authHeader == "" || authHeader == "Bearer" {
		// No auth header provided, continue without authentication
		// Individual operations will handle authorization requirements
		next(ctx)
		return
	}

	// Authenticate user
	authCtx, err := authenticateToken(authHeader)
	if err != nil {
		// Invalid token - let operation handlers decide if auth is required
		util.Logger.Debugf("Authentication failed in middleware: %v", err)
		next(ctx)
		return
	}

	// Attach auth context to the request context
	ctx = huma.WithValue(ctx, AuthContextKey{}, authCtx)
	next(ctx)
}

// GetAuthContextFromHuma extracts auth context from Huma context
func GetAuthContextFromHuma(ctx huma.Context) *AuthContext {
	if authCtx, ok := ctx.Context().Value(AuthContextKey{}).(*AuthContext); ok {
		return authCtx
	}
	return nil
}

// GetAuthContextFromContext extracts auth context from standard context
func GetAuthContextFromContext(ctx context.Context) *AuthContext {
	if authCtx, ok := ctx.Value(AuthContextKey{}).(*AuthContext); ok {
		return authCtx
	}
	return nil
}

// RequireAuth middleware for operations that require authentication
func RequireAuth(acceptableRoles ...Role) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		authCtx := GetAuthContextFromHuma(ctx)
		if authCtx == nil {
			// Set status and write error response
			ctx.SetStatus(http.StatusUnauthorized)
			return
		}

		// Check if user has acceptable role
		if len(acceptableRoles) > 0 {
			hasRole := false
			if authCtx.IsLegacyJWT {
				// For legacy JWT, check the single role
				for _, role := range acceptableRoles {
					if string(role) == authCtx.Role {
						hasRole = true
						break
					}
				}
			} else {
				// For Logto tokens, check multiple roles
				for _, role := range acceptableRoles {
					if slices.Contains(authCtx.User.Role, string(role)) {
						hasRole = true
						break
					}
				}
			}

			if !hasRole {
				ctx.SetStatus(http.StatusForbidden)
				return
			}
		}

		next(ctx)
	}
}

// authenticateToken handles token authentication (extracted from AuthenticateUser)
func authenticateToken(authHeader string) (*AuthContext, error) {
	denied := errors.New("account unavailable")
	if strings.Count(authHeader, ".") == 2 {
		if token, claims, err := util.ParseToken(authHeader); err == nil && token.Valid {
			if claims.Role == "client" {
				if !repo.IsUserID(claims.Who) {
					return nil, denied
				}
				client, err := repo.GetClientByUserID(claims.Who)
				if err != nil || client.UserID == "" {
					return nil, denied
				}
				return &AuthContext{ID: claims.Who, Role: "client", IsLegacyJWT: true}, nil
			}
			// Do not trust a role in a previously issued session after removal.
			m, err := repo.GetActiveMemberByUserID(claims.Who)
			if err != nil || m.Role != claims.Role {
				return nil, denied
			}
			return &AuthContext{ID: m.UserID, Member: m, Role: m.Role, IsLegacyJWT: true}, nil
		}
	}
	tokenStr, err := util.GetTokenString(authHeader)
	if err != nil {
		return nil, denied
	}
	info, err := service.LogtoServiceApp.FetchUserInfo(tokenStr)
	if err != nil || info.Sub == "" {
		return nil, denied
	}
	auth := &AuthContext{User: AuthContextUser{UserInfo: info, Role: []string{"client"}}, Role: "client"}
	if !slices.Contains(info.Roles, "Repair Member") && !slices.Contains(info.Roles, "Repair Admin") {
		return auth, nil
	}
	m, err := repo.GetMemberByLogtoId(info.Sub)
	if err != nil {
		return nil, denied
	}
	// Client capabilities survive membership removal, even with stale provider roles.
	if m.Role != "admin" && m.Role != "member" {
		return auth, nil
	}
	auth.ID, auth.Member, auth.Role = m.UserID, m, "member"
	auth.User.Role = append(auth.User.Role, "member")
	if m.Role == "admin" && slices.Contains(info.Roles, "Repair Admin") {
		auth.Role = "admin"
		auth.User.Role = append(auth.User.Role, "admin")
	}
	return auth, nil
}

// AuthenticateUserWithContext is an updated version that uses context-based auth when available
func AuthenticateUserWithContext(ctx context.Context, authHeader string, acceptableRoles ...Role) (*AuthContext, error) {
	// First try to get auth context from context (set by middleware)
	if authCtx := GetAuthContextFromContext(ctx); authCtx != nil {
		// Check if user has acceptable role
		if len(acceptableRoles) > 0 {
			hasRole := false
			if authCtx.IsLegacyJWT {
				// For legacy JWT, check the single role
				for _, role := range acceptableRoles {
					if string(role) == authCtx.Role {
						hasRole = true
						break
					}
				}
			} else {
				// For Logto tokens, check multiple roles
				for _, role := range acceptableRoles {
					if slices.Contains(authCtx.User.Role, string(role)) {
						hasRole = true
						break
					}
				}
			}

			if !hasRole {
				return nil, huma.Error401Unauthorized("not authorized")
			}
		}
		return authCtx, nil
	}

	// Fallback to original implementation for backward compatibility
	return AuthenticateUser(authHeader, acceptableRoles...)
}
