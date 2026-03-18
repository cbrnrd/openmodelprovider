package auth

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/cbrnrd/openmodelprovider/pkg/config"
)

// OAuth2Authenticator validates OAuth2/JWT bearer tokens using JWKS.
type OAuth2Authenticator struct {
	jwks      keyfunc.Keyfunc
	cancel    context.CancelFunc
	issuer    string
	audience  string
	roleClaim string
	defaults  *Limits
}

// NewOAuth2Authenticator creates an authenticator that validates JWTs
// against the given JWKS URL with issuer and audience validation.
func NewOAuth2Authenticator(cfg *config.OAuth2Auth) (*OAuth2Authenticator, error) {
	if cfg.JWKSURL == "" {
		return nil, fmt.Errorf("oauth2: jwks_url is required")
	}

	ctx, cancel := context.WithCancel(context.Background())
	k, err := keyfunc.NewDefaultCtx(ctx, []string{cfg.JWKSURL})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("oauth2: create JWKS client: %w", err)
	}

	roleClaim := cfg.RoleClaim
	if roleClaim == "" {
		roleClaim = "roles"
	}

	return &OAuth2Authenticator{
		jwks:      k,
		cancel:    cancel,
		issuer:    cfg.Issuer,
		audience:  cfg.Audience,
		roleClaim: roleClaim,
		defaults:  limitsFromConfig(cfg.DefaultLimits),
	}, nil
}

// Close shuts down the background JWKS refresh.
func (a *OAuth2Authenticator) Close() {
	a.cancel()
}

// Authenticate validates a JWT from the Authorization: Bearer <token> header.
func (a *OAuth2Authenticator) Authenticate(r *http.Request) (*Identity, error) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return nil, nil
	}
	tokenStr := header[7:]

	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}),
	}
	if a.issuer != "" {
		opts = append(opts, jwt.WithIssuer(a.issuer))
	}
	if a.audience != "" {
		opts = append(opts, jwt.WithAudience(a.audience))
	}

	token, err := jwt.Parse(tokenStr, a.jwks.KeyfuncCtx(r.Context()), opts...)
	if err != nil || !token.Valid {
		return nil, ErrInvalidCredentials
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, ErrInvalidCredentials
	}

	sub, _ := claims.GetSubject()
	if sub == "" {
		sub = "unknown"
	}

	return &Identity{
		Subject: sub,
		Roles:   extractRoles(claims, a.roleClaim),
		Limits:  a.defaults,
		Method:  "oauth2",
	}, nil
}

// extractRoles reads the role claim from JWT claims. Supports both
// a string slice and a single string value.
func extractRoles(claims jwt.MapClaims, claimName string) []string {
	val, ok := claims[claimName]
	if !ok {
		return nil
	}
	switch v := val.(type) {
	case []any:
		roles := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				roles = append(roles, s)
			}
		}
		return roles
	case string:
		return []string{v}
	default:
		return nil
	}
}
