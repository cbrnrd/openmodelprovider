package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cbrnrd/openmodelprovider/pkg/config"
)

func TestParse(t *testing.T) {
	data := []byte(`
apps:
  fast:
    provider: openai
    model: gpt-4o-mini
  smart:
    provider: anthropic
    model: claude-sonnet-4-20250514
  vision:
    provider: vertex
    model: gemini-2.0-flash
`)

	cfg, err := config.Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(cfg.Apps) != 3 {
		t.Fatalf("expected 3 apps, got %d", len(cfg.Apps))
	}

	fast := cfg.Apps["fast"]
	if fast.Provider != "openai" || fast.Model != "gpt-4o-mini" {
		t.Errorf("unexpected fast app: %+v", fast)
	}

	smart := cfg.Apps["smart"]
	if smart.Provider != "anthropic" || smart.Model != "claude-sonnet-4-20250514" {
		t.Errorf("unexpected smart app: %+v", smart)
	}

	vision := cfg.Apps["vision"]
	if vision.Provider != "vertex" || vision.Model != "gemini-2.0-flash" {
		t.Errorf("unexpected vision app: %+v", vision)
	}
}

func TestParseEmpty(t *testing.T) {
	cfg, err := config.Parse([]byte(""))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cfg.Apps) != 0 {
		t.Errorf("expected 0 apps, got %d", len(cfg.Apps))
	}
}

func TestLoad(t *testing.T) {
	content := []byte(`
apps:
  test:
    provider: openai
    model: gpt-4o
`)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if len(cfg.Apps) != 1 {
		t.Fatalf("expected 1 app, got %d", len(cfg.Apps))
	}
	if cfg.Apps["test"].Provider != "openai" {
		t.Errorf("unexpected provider: %s", cfg.Apps["test"].Provider)
	}
}

func TestParseAuthorization(t *testing.T) {
	data := []byte(`
auth:
  required: true
  admin_role: superadmin
  allowed_roles:
    - admin
    - operator
  bearer:
    tokens:
      - token: "tok"
        subject: "svc"
        roles: ["reader"]

apps:
  internal:
    provider: openai
    model: gpt-4o
    allowed_roles:
      - admin
  public:
    provider: openai
    model: gpt-4o-mini
`)
	cfg, err := config.Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if cfg.Auth == nil {
		t.Fatal("expected auth config")
	}
	if cfg.Auth.AdminRole != "superadmin" {
		t.Errorf("expected admin_role %q, got %q", "superadmin", cfg.Auth.AdminRole)
	}
	if len(cfg.Auth.AllowedRoles) != 2 || cfg.Auth.AllowedRoles[0] != "admin" {
		t.Errorf("unexpected auth allowed_roles: %v", cfg.Auth.AllowedRoles)
	}

	internal := cfg.Apps["internal"]
	if len(internal.AllowedRoles) != 1 || internal.AllowedRoles[0] != "admin" {
		t.Errorf("unexpected internal allowed_roles: %v", internal.AllowedRoles)
	}
	public := cfg.Apps["public"]
	if len(public.AllowedRoles) != 0 {
		t.Errorf("expected no allowed_roles for public, got %v", public.AllowedRoles)
	}
}

func TestLoadMissing(t *testing.T) {
	_, err := config.Load("/nonexistent/config.yaml")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}
