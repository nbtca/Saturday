package middleware

import (
	"context"
	"slices"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/service"
)

// AuthContext represents the authentication context for Huma operations
type AuthContext struct {
	User        AuthContextUser
	ID          string
	Member      interface{}
	Role        string
	IsLegacyJWT bool
}

// GetAuthContext extracts auth context from context
func GetAuthContext(ctx context.Context) *AuthContext {
	return GetAuthContextFromContext(ctx)
}

// AuthenticateUser handles authentication for Huma operations
func AuthenticateUser(authHeader string, acceptableRoles ...Role) (*AuthContext, error) {
	if authHeader == "" {
		return nil, huma.Error401Unauthorized("not authorized, missing token")
	}

	auth, err := authenticateToken(authHeader)
	if err != nil {
		return nil, huma.Error401Unauthorized("not authorized")
	}
	for _, role := range acceptableRoles {
		if auth.Role == string(role) || (!auth.IsLegacyJWT && slices.Contains(auth.User.Role, string(role))) {
			return auth, nil
		}
	}
	return nil, huma.Error401Unauthorized("not authorized")
}

// LoadEvent loads an event by ID
func LoadEvent(eventId string) (model.Event, error) {
	event, err := service.EventServiceApp.GetEventByKey(eventId)
	if err != nil {
		return model.Event{}, huma.Error422UnprocessableEntity(err.Error())
	}
	return event, nil
}

// GetClientIdFromAuth extracts client ID from authentication context
func GetClientIdFromAuth(auth *AuthContext) (int64, error) {
	if auth.IsLegacyJWT {
		// For legacy JWT tokens, parse the ID
		return strconv.ParseInt(auth.ID, 10, 64)
	}

	// For Logto tokens, create client by Logto ID if not exists
	if auth.User.UserInfo.Sub != "" {
		client, err := service.ClientServiceApp.CreateClientByLogtoIdIfNotExists(auth.User.UserInfo.Sub)
		if err != nil {
			return 0, err
		}
		return client.ClientId, nil
	}

	// Fallback to parsing ID
	return strconv.ParseInt(auth.ID, 10, 64)
}

// CreateIdentityFromAuth creates a model.Identity from AuthContext
func CreateIdentityFromAuth(auth *AuthContext) model.Identity {
	identity := model.Identity{
		Id:   auth.ID,
		Role: auth.Role,
	}

	if member, ok := auth.Member.(model.Member); ok {
		identity.Member = member
	}

	return identity
}

// MustGetAuthContext extracts auth context from context, panics if not found
func MustGetAuthContext(ctx context.Context) *AuthContext {
	authCtx := GetAuthContextFromContext(ctx)
	if authCtx == nil {
		panic("MustGetAuthContext called but no auth context found")
	}
	return authCtx
}

// GetClientIdFromAuthContext extracts client ID from auth context in context
func GetClientIdFromAuthContext(ctx context.Context) (int64, error) {
	authCtx := GetAuthContextFromContext(ctx)
	if authCtx == nil {
		return 0, huma.Error401Unauthorized("no authentication context found")
	}
	return GetClientIdFromAuth(authCtx)
}

// MustGetEventContext placeholder - not used in new approach
func MustGetEventContext(ctx context.Context) struct{ Event model.Event } {
	// This function is not used in the new approach
	panic("MustGetEventContext should not be called in new Huma operations")
}
