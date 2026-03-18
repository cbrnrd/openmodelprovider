package auth

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/cbrnrd/openmodelprovider/pkg/config"
)

// BearerAuthenticator validates static bearer tokens from the Authorization header.
type BearerAuthenticator struct {
	tokens []tokenEntry
}

type tokenEntry struct {
	token    string
	identity *Identity
}

// NewBearerAuthenticator creates an authenticator from bearer token config.
func NewBearerAuthenticator(cfg *config.BearerAuth) *BearerAuthenticator {
	entries := make([]tokenEntry, 0, len(cfg.Tokens))
	for _, t := range cfg.Tokens {
		entries = append(entries, tokenEntry{
			token: t.Token,
			identity: &Identity{
				Subject: t.Subject,
				Roles:   t.Roles,
				Limits:  limitsFromConfig(t.Limits),
				Method:  "bearer",
			},
		})
	}
	return &BearerAuthenticator{tokens: entries}
}

// Authenticate checks the Authorization: Bearer <token> header.
func (a *BearerAuthenticator) Authenticate(r *http.Request) (*Identity, error) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return nil, nil
	}
	token := header[7:]

	for _, e := range a.tokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(e.token)) == 1 {
			return e.identity, nil
		}
	}
	return nil, ErrInvalidCredentials
}

func limitsFromConfig(cl *config.Limits) *Limits {
	if cl == nil {
		return nil
	}
	return &Limits{
		RequestsPerMinute: cl.RequestsPerMinute,
		RequestsPerDay:    cl.RequestsPerDay,
	}
}
