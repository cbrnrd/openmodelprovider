package auth

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"github.com/cbrnrd/openmodelprovider/pkg/config"
)

// MTLSAuthenticator validates client certificates presented via mTLS.
// It matches certificates by their SHA-256 fingerprint.
type MTLSAuthenticator struct {
	clients map[string]*Identity // keyed by normalized fingerprint
}

// NewMTLSAuthenticator creates an authenticator from mTLS client config.
func NewMTLSAuthenticator(cfg *config.MTLSAuth) *MTLSAuthenticator {
	clients := make(map[string]*Identity, len(cfg.Clients))
	for _, c := range cfg.Clients {
		clients[normalizeFingerprint(c.Fingerprint)] = &Identity{
			Subject: c.Subject,
			Roles:   c.Roles,
			Limits:  limitsFromConfig(c.Limits),
			Method:  "mtls",
		}
	}
	return &MTLSAuthenticator{clients: clients}
}

// Authenticate checks the TLS peer certificates for a known client.
func (a *MTLSAuthenticator) Authenticate(r *http.Request) (*Identity, error) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return nil, nil
	}

	cert := r.TLS.PeerCertificates[0]
	fp := fmt.Sprintf("sha256:%x", sha256.Sum256(cert.Raw))

	if id, ok := a.clients[fp]; ok {
		return id, nil
	}
	return nil, ErrInvalidCredentials
}

// normalizeFingerprint lowercases and strips any separators from a fingerprint.
func normalizeFingerprint(fp string) string {
	fp = strings.ToLower(fp)
	fp = strings.ReplaceAll(fp, ":", "")
	// Re-add the sha256: prefix if it was present.
	if strings.HasPrefix(fp, "sha256") {
		return "sha256:" + fp[6:]
	}
	return "sha256:" + fp
}
