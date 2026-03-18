package auth_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/auth"
	"github.com/cbrnrd/openmodelprovider/pkg/config"
)

// --- Bearer tests ---

func TestBearerAuthenticator(t *testing.T) {
	a := auth.NewBearerAuthenticator(&config.BearerAuth{
		Tokens: []config.BearerToken{
			{Token: "test-token-1", Subject: "svc-a", Roles: []string{"admin"}, Limits: &config.Limits{RequestsPerMinute: 10}},
			{Token: "test-token-2", Subject: "svc-b", Roles: []string{"reader"}},
		},
	})

	tests := []struct {
		name       string
		authHeader string
		wantID     bool
		wantErr    bool
		subject    string
	}{
		{"valid token", "Bearer test-token-1", true, false, "svc-a"},
		{"valid token 2", "Bearer test-token-2", true, false, "svc-b"},
		{"invalid token", "Bearer wrong-token", false, true, ""},
		{"no header", "", false, false, ""},
		{"not bearer", "Basic abc123", false, false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.authHeader != "" {
				r.Header.Set("Authorization", tt.authHeader)
			}

			id, err := a.Authenticate(r)
			if tt.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantID && id == nil {
				t.Fatal("expected identity")
			}
			if !tt.wantID && id != nil {
				t.Fatalf("unexpected identity: %+v", id)
			}
			if id != nil && id.Subject != tt.subject {
				t.Errorf("expected subject %q, got %q", tt.subject, id.Subject)
			}
		})
	}
}

func TestBearerRolesAndLimits(t *testing.T) {
	a := auth.NewBearerAuthenticator(&config.BearerAuth{
		Tokens: []config.BearerToken{
			{Token: "tok", Subject: "s", Roles: []string{"admin", "writer"}, Limits: &config.Limits{RequestsPerMinute: 5, RequestsPerDay: 100}},
		},
	})

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer tok")

	id, err := a.Authenticate(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !id.HasRole("admin") {
		t.Error("expected admin role")
	}
	if !id.HasRole("writer") {
		t.Error("expected writer role")
	}
	if id.HasRole("reader") {
		t.Error("should not have reader role")
	}
	if id.Limits == nil || id.Limits.RequestsPerMinute != 5 || id.Limits.RequestsPerDay != 100 {
		t.Errorf("unexpected limits: %+v", id.Limits)
	}
}

// --- mTLS tests ---

func TestMTLSAuthenticator(t *testing.T) {
	// Generate a self-signed cert for testing.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-client"},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(time.Hour),
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}

	fp := fmt.Sprintf("sha256:%x", sha256.Sum256(cert.Raw))

	a := auth.NewMTLSAuthenticator(&config.MTLSAuth{
		Clients: []config.MTLSClient{
			{Fingerprint: fp, Subject: "test-client", Roles: []string{"service"}},
		},
	})

	t.Run("valid cert", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}

		id, err := a.Authenticate(r)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if id == nil {
			t.Fatal("expected identity")
		}
		if id.Subject != "test-client" {
			t.Errorf("expected subject test-client, got %q", id.Subject)
		}
		if id.Method != "mtls" {
			t.Errorf("expected method mtls, got %q", id.Method)
		}
	})

	t.Run("no TLS", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		id, err := a.Authenticate(r)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if id != nil {
			t.Fatal("expected nil identity for non-TLS request")
		}
	})

	t.Run("unknown cert", func(t *testing.T) {
		key2, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl2 := &x509.Certificate{
			SerialNumber: big.NewInt(2),
			Subject:      pkix.Name{CommonName: "unknown"},
			NotBefore:    time.Now(),
			NotAfter:     time.Now().Add(time.Hour),
		}
		certDER2, _ := x509.CreateCertificate(rand.Reader, tmpl2, tmpl2, &key2.PublicKey, key2)
		cert2, _ := x509.ParseCertificate(certDER2)

		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert2}}

		_, err := a.Authenticate(r)
		if err == nil {
			t.Fatal("expected error for unknown cert")
		}
	})
}

// --- Usage tracker tests ---

func TestUsageTracker(t *testing.T) {
	tracker := auth.NewUsageTracker()
	limits := &auth.Limits{RequestsPerMinute: 3}

	for i := 0; i < 3; i++ {
		if !tracker.Allow("user1", limits) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if tracker.Allow("user1", limits) {
		t.Fatal("request 4 should be denied")
	}

	// Different subject should be independent.
	if !tracker.Allow("user2", limits) {
		t.Fatal("user2 should be allowed")
	}
}

func TestUsageTrackerNilLimits(t *testing.T) {
	tracker := auth.NewUsageTracker()
	for i := 0; i < 100; i++ {
		if !tracker.Allow("unlimited", nil) {
			t.Fatal("nil limits should always allow")
		}
	}
}

func TestUsageTrackerZeroLimits(t *testing.T) {
	tracker := auth.NewUsageTracker()
	limits := &auth.Limits{} // both zero
	for i := 0; i < 100; i++ {
		if !tracker.Allow("zero", limits) {
			t.Fatal("zero limits should always allow")
		}
	}
}

// --- Middleware tests ---

func TestMiddlewareRequired(t *testing.T) {
	bearer := auth.NewBearerAuthenticator(&config.BearerAuth{
		Tokens: []config.BearerToken{
			{Token: "valid", Subject: "test"},
		},
	})
	mw := auth.NewMiddleware(zap.NewNop(), []auth.Authenticator{bearer}, auth.WithRequired(true))

	handler := mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := auth.IdentityFromContext(r.Context())
		if id == nil {
			t.Error("expected identity in context")
		}
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("authenticated", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", w.Code)
		}
	})

	t.Run("unauthenticated", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", w.Code)
		}
	})

	t.Run("invalid credentials", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer wrong")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", w.Code)
		}
	})
}

func TestMiddlewareOptional(t *testing.T) {
	bearer := auth.NewBearerAuthenticator(&config.BearerAuth{
		Tokens: []config.BearerToken{
			{Token: "valid", Subject: "test"},
		},
	})
	mw := auth.NewMiddleware(zap.NewNop(), []auth.Authenticator{bearer}, auth.WithRequired(false))

	handler := mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for optional auth, got %d", w.Code)
	}
}

func TestMiddlewareRateLimiting(t *testing.T) {
	bearer := auth.NewBearerAuthenticator(&config.BearerAuth{
		Tokens: []config.BearerToken{
			{Token: "limited", Subject: "svc", Limits: &config.Limits{RequestsPerMinute: 2}},
		},
	})
	mw := auth.NewMiddleware(zap.NewNop(), []auth.Authenticator{bearer}, auth.WithRequired(true))

	handler := mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 2; i++ {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer limited")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i+1, w.Code)
		}
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer limited")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429, got %d", w.Code)
	}
}

// --- Authorization tests ---

func TestHasAnyRole(t *testing.T) {
	id := &auth.Identity{Subject: "s", Roles: []string{"reader", "writer"}}
	if !id.HasAnyRole([]string{"admin", "reader"}) {
		t.Error("expected true: identity has reader")
	}
	if id.HasAnyRole([]string{"admin", "superadmin"}) {
		t.Error("expected false: identity has neither role")
	}
	if id.HasAnyRole(nil) {
		t.Error("expected false for nil roles")
	}
}

func TestAuthorize(t *testing.T) {
	admin := &auth.Identity{Subject: "admin-user", Roles: []string{"admin"}}
	reader := &auth.Identity{Subject: "reader-user", Roles: []string{"reader"}}
	writer := &auth.Identity{Subject: "writer-user", Roles: []string{"writer"}}

	tests := []struct {
		name         string
		id           *auth.Identity
		allowedRoles []string
		adminRole    string
		want         bool
	}{
		{"no restrictions", reader, nil, "", true},
		{"empty allowed roles", reader, []string{}, "", true},
		{"matching role", reader, []string{"reader"}, "", true},
		{"non-matching role", writer, []string{"reader"}, "", false},
		{"admin bypass", admin, []string{"reader"}, "admin", true},
		{"admin role not configured", admin, []string{"reader"}, "", false},
		{"nil identity with restrictions", nil, []string{"reader"}, "", false},
		{"nil identity no restrictions", nil, nil, "", true},
		{"multiple allowed roles match", writer, []string{"reader", "writer"}, "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := auth.Authorize(tt.id, tt.allowedRoles, tt.adminRole)
			if got != tt.want {
				t.Errorf("Authorize() = %v, want %v", got, tt.want)
			}
		})
	}
}

// --- Context helpers test ---

func TestIdentityContext(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if id := auth.IdentityFromContext(r.Context()); id != nil {
		t.Fatal("expected nil identity from empty context")
	}

	id := &auth.Identity{Subject: "test", Roles: []string{"admin"}}
	ctx := auth.ContextWithIdentity(r.Context(), id)
	got := auth.IdentityFromContext(ctx)
	if got == nil || got.Subject != "test" {
		t.Errorf("expected identity with subject test, got %+v", got)
	}
}
