package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/cbrnrd/openmodelprovider/pkg/api"
	"github.com/cbrnrd/openmodelprovider/pkg/auth"
	"github.com/cbrnrd/openmodelprovider/pkg/config"
	"github.com/cbrnrd/openmodelprovider/pkg/omp"

	// Register providers via init().
	_ "github.com/cbrnrd/openmodelprovider/pkg/provider/anthropic"
	_ "github.com/cbrnrd/openmodelprovider/pkg/provider/openai"
	_ "github.com/cbrnrd/openmodelprovider/pkg/provider/vertex"
)

func main() {
	logger, err := zap.NewProduction()
	if err != nil {
		panic("failed to create logger: " + err.Error())
	}
	defer func() { _ = logger.Sync() }()

	omp.SetLogger(logger)

	providers := omp.Providers()
	if len(providers) == 0 {
		logger.Fatal("no providers initialized; set at least one provider's environment variables")
	}

	// Load configuration if a config file is specified.
	var cfg *config.Config
	cfgPath := os.Getenv("CONFIG_FILE")
	if cfgPath != "" {
		cfg, err = config.Load(cfgPath)
		if err != nil {
			logger.Fatal("failed to load config", zap.String("path", cfgPath), zap.Error(err))
		}
	}

	// Build auth middleware before creating the server (chi requires
	// middleware to be registered before routes).
	var serverMiddlewares []func(http.Handler) http.Handler
	if cfg != nil && cfg.Auth != nil {
		var authenticators []auth.Authenticator

		if cfg.Auth.MTLS != nil && len(cfg.Auth.MTLS.Clients) > 0 {
			authenticators = append(authenticators, auth.NewMTLSAuthenticator(cfg.Auth.MTLS))
			logger.Info("enabled mTLS authentication", zap.Int("clients", len(cfg.Auth.MTLS.Clients)))
		}
		if cfg.Auth.Bearer != nil && len(cfg.Auth.Bearer.Tokens) > 0 {
			authenticators = append(authenticators, auth.NewBearerAuthenticator(cfg.Auth.Bearer))
			logger.Info("enabled bearer token authentication", zap.Int("tokens", len(cfg.Auth.Bearer.Tokens)))
		}
		if cfg.Auth.OAuth2 != nil {
			oa, err := auth.NewOAuth2Authenticator(cfg.Auth.OAuth2)
			if err != nil {
				logger.Fatal("failed to initialize OAuth2 authenticator", zap.Error(err))
			}
			defer oa.Close()
			authenticators = append(authenticators, oa)
			logger.Info("enabled OAuth2/JWT authentication", zap.String("issuer", cfg.Auth.OAuth2.Issuer))
		}

		if len(authenticators) > 0 {
			mw := auth.NewMiddleware(logger, authenticators, auth.WithRequired(cfg.Auth.Required))
			serverMiddlewares = append(serverMiddlewares, mw.Handler)
			logger.Info("authentication middleware enabled", zap.Bool("required", cfg.Auth.Required))
		}
	}

	srv := api.New(logger, serverMiddlewares...)

	// Configure authorization settings.
	if cfg != nil && cfg.Auth != nil {
		if cfg.Auth.AdminRole != "" {
			srv.SetAdminRole(cfg.Auth.AdminRole)
			logger.Info("configured admin role", zap.String("role", cfg.Auth.AdminRole))
		}
		if len(cfg.Auth.AllowedRoles) > 0 {
			srv.SetAllowedRoles(cfg.Auth.AllowedRoles)
			logger.Info("configured global allowed roles", zap.Strings("roles", cfg.Auth.AllowedRoles))
		}
	}

	// Apply defaults before registering apps so apps inherit them.
	if cfg != nil && cfg.Defaults != nil {
		var timeout time.Duration
		if cfg.Defaults.Timeout != "" {
			timeout, err = time.ParseDuration(cfg.Defaults.Timeout)
			if err != nil {
				logger.Fatal("invalid default timeout", zap.String("timeout", cfg.Defaults.Timeout), zap.Error(err))
			}
		}
		srv.SetDefaults(timeout, cfg.Defaults.MaxRetries)
		logger.Info("applied defaults", zap.Duration("timeout", timeout), zap.Int("max_retries", cfg.Defaults.MaxRetries))
	}

	for name, p := range providers {
		srv.RegisterProvider(name, p)
	}

	if cfg != nil {
		for name, appCfg := range cfg.Apps {
			if err := srv.RegisterApp(name, appCfg); err != nil {
				logger.Fatal("failed to register app", zap.String("app", name), zap.Error(err))
			}
			logger.Info("registered app", zap.String("app", name), zap.String("provider", appCfg.Provider), zap.String("model", appCfg.Model))
		}
	}

	// Set up hot config reload (SIGHUP + admin endpoint).
	if cfgPath != "" {
		reloadFn := func() error {
			newCfg, err := config.Load(cfgPath)
			if err != nil {
				return err
			}
			return srv.ReloadApps(newCfg)
		}
		srv.SetReloadFunc(reloadFn)

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGHUP)
		go func() {
			for range sigCh {
				logger.Info("received SIGHUP, reloading config", zap.String("path", cfgPath))
				if err := reloadFn(); err != nil {
					logger.Error("config reload failed", zap.Error(err))
				} else {
					logger.Info("config reloaded successfully")
				}
			}
		}()
		logger.Info("hot config reload enabled (SIGHUP or POST /v1/admin/reload)", zap.String("config", cfgPath))
	}

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	shutdownTimeout := 15 * time.Second
	if v := os.Getenv("SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			logger.Fatal("invalid SHUTDOWN_TIMEOUT", zap.String("value", v), zap.Error(err))
		}
		shutdownTimeout = d
	}

	server := &http.Server{
		Addr:    addr,
		Handler: srv,
	}

	// Configure TLS if specified.
	if cfg != nil && cfg.TLS != nil && cfg.TLS.CertFile != "" {
		server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}

		// If a client CA is configured, enable mTLS at the TLS level.
		if cfg.Auth != nil && cfg.Auth.MTLS != nil && cfg.Auth.MTLS.CAFile != "" {
			caCert, err := os.ReadFile(cfg.Auth.MTLS.CAFile)
			if err != nil {
				logger.Fatal("failed to read client CA file", zap.String("path", cfg.Auth.MTLS.CAFile), zap.Error(err))
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(caCert) {
				logger.Fatal("failed to parse client CA certificate")
			}
			server.TLSConfig.ClientCAs = pool
			server.TLSConfig.ClientAuth = tls.VerifyClientCertIfGiven
			logger.Info("mTLS client verification enabled")
		}
	}

	// Start server in a goroutine.
	go func() {
		if server.TLSConfig != nil {
			logger.Info("starting TLS server", zap.String("addr", addr))
			if err := server.ListenAndServeTLS(cfg.TLS.CertFile, cfg.TLS.KeyFile); err != nil && err != http.ErrServerClosed {
				logger.Fatal("server failed", zap.Error(err))
			}
		} else {
			logger.Info("starting server", zap.String("addr", addr))
			if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				logger.Fatal("server failed", zap.Error(err))
			}
		}
	}()

	// Wait for SIGINT or SIGTERM, then gracefully shut down.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	logger.Info("shutting down server", zap.String("signal", sig.String()))

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		logger.Error("server shutdown error", zap.Error(err))
	} else {
		logger.Info("server stopped gracefully")
	}
}
