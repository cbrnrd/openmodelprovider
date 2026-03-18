// Package config provides configuration loading for the openmodelprovider service.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Fallback defines an alternative provider+model to try when the primary fails.
type Fallback struct {
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
}

// App defines a named application that maps to a specific provider and model.
type App struct {
	Provider     string     `yaml:"provider"`
	Model        string     `yaml:"model"`
	Timeout      string     `yaml:"timeout,omitempty"`
	MaxRetries   int        `yaml:"max_retries,omitempty"`
	Fallbacks    []Fallback `yaml:"fallbacks,omitempty"`
	AllowedRoles []string   `yaml:"allowed_roles,omitempty"`
}

// Defaults defines default timeout and retry settings applied to all requests.
type Defaults struct {
	Timeout    string `yaml:"timeout"`
	MaxRetries int    `yaml:"max_retries"`
}

// Limits defines usage limits for an authenticated entity.
type Limits struct {
	RequestsPerMinute int `yaml:"requests_per_minute" json:"requests_per_minute,omitempty"`
	RequestsPerDay    int `yaml:"requests_per_day" json:"requests_per_day,omitempty"`
}

// BearerToken defines a static bearer token mapped to an identity.
type BearerToken struct {
	Token   string   `yaml:"token"`
	Subject string   `yaml:"subject"`
	Roles   []string `yaml:"roles"`
	Limits  *Limits  `yaml:"limits,omitempty"`
}

// BearerAuth configures bearer token authentication.
type BearerAuth struct {
	Tokens []BearerToken `yaml:"tokens"`
}

// MTLSClient maps a client certificate fingerprint to an identity.
type MTLSClient struct {
	Fingerprint string   `yaml:"fingerprint"`
	Subject     string   `yaml:"subject"`
	Roles       []string `yaml:"roles"`
	Limits      *Limits  `yaml:"limits,omitempty"`
}

// MTLSAuth configures mutual TLS client certificate authentication.
type MTLSAuth struct {
	CAFile  string       `yaml:"ca_file"`
	Clients []MTLSClient `yaml:"clients"`
}

// OAuth2Auth configures OAuth2/JWT authentication.
type OAuth2Auth struct {
	Issuer        string  `yaml:"issuer"`
	JWKSURL       string  `yaml:"jwks_url"`
	Audience      string  `yaml:"audience"`
	RoleClaim     string  `yaml:"role_claim"`
	DefaultLimits *Limits `yaml:"default_limits,omitempty"`
}

// Auth is the top-level authentication configuration.
type Auth struct {
	Required     bool        `yaml:"required"`
	AdminRole    string      `yaml:"admin_role,omitempty"`
	AllowedRoles []string    `yaml:"allowed_roles,omitempty"`
	Bearer       *BearerAuth `yaml:"bearer,omitempty"`
	MTLS         *MTLSAuth   `yaml:"mtls,omitempty"`
	OAuth2       *OAuth2Auth `yaml:"oauth2,omitempty"`
}

// TLS configures the server's TLS settings.
type TLS struct {
	CertFile     string `yaml:"cert_file"`
	KeyFile      string `yaml:"key_file"`
	ClientCAFile string `yaml:"client_ca_file"`
}

// Config is the top-level configuration for the service.
type Config struct {
	TLS      *TLS           `yaml:"tls,omitempty"`
	Auth     *Auth          `yaml:"auth,omitempty"`
	Defaults *Defaults      `yaml:"defaults,omitempty"`
	Apps     map[string]App `yaml:"apps"`
}

// Load reads and parses a YAML configuration file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read file: %w", err)
	}
	return Parse(data)
}

// Parse parses YAML bytes into a Config.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config: parse: %w", err)
	}
	if cfg.Apps == nil {
		cfg.Apps = make(map[string]App)
	}
	return &cfg, nil
}
