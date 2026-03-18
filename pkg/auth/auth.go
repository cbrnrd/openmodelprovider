// Package auth provides authentication and authorization middleware
// supporting bearer tokens, mTLS, and OAuth2/JWT.
package auth

import (
	"context"
	"errors"
	"net/http"
)

type contextKey int

const identityKey contextKey = iota

// ErrInvalidCredentials is returned when credentials are present but invalid.
var ErrInvalidCredentials = errors.New("invalid credentials")

// Identity represents an authenticated entity with roles and optional usage limits.
type Identity struct {
	Subject string
	Roles   []string
	Limits  *Limits
	Method  string // "bearer", "mtls", or "oauth2"
}

// HasRole reports whether the identity has the given role.
func (id *Identity) HasRole(role string) bool {
	for _, r := range id.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// HasAnyRole reports whether the identity has at least one of the given roles.
func (id *Identity) HasAnyRole(roles []string) bool {
	for _, role := range roles {
		if id.HasRole(role) {
			return true
		}
	}
	return false
}

// Authorize checks whether the identity is allowed to access a resource
// protected by the given allowed roles. It returns true if:
//   - allowedRoles is empty (no restriction)
//   - the identity has the admin role (if configured)
//   - the identity has at least one of the allowed roles
//
// An unauthenticated caller (nil identity) is denied when allowedRoles is set.
func Authorize(id *Identity, allowedRoles []string, adminRole string) bool {
	if len(allowedRoles) == 0 {
		return true
	}
	if id == nil {
		return false
	}
	if adminRole != "" && id.HasRole(adminRole) {
		return true
	}
	return id.HasAnyRole(allowedRoles)
}

// Limits defines usage limits for an authenticated entity.
type Limits struct {
	RequestsPerMinute int
	RequestsPerDay    int
}

// Authenticator validates a request and returns the caller's identity.
// Returns nil, nil if this authenticator does not apply to the request
// (e.g., no bearer token present). Returns nil, error if credentials
// were present but invalid.
type Authenticator interface {
	Authenticate(r *http.Request) (*Identity, error)
}

// IdentityFromContext returns the authenticated identity from the request
// context, or nil if unauthenticated.
func IdentityFromContext(ctx context.Context) *Identity {
	id, _ := ctx.Value(identityKey).(*Identity)
	return id
}

// ContextWithIdentity stores an identity in the context.
func ContextWithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, identityKey, id)
}
