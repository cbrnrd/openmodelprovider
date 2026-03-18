package omp

import (
	"maps"
	"sync"

	"go.uber.org/zap"
)

var (
	mu        sync.RWMutex
	providers = make(map[string]Provider)
	logger    = zap.NewNop()
)

// SetLogger sets the package-level logger used by providers during init.
func SetLogger(l *zap.Logger) {
	mu.Lock()
	defer mu.Unlock()
	logger = l
}

// Logger returns the package-level logger.
func Logger() *zap.Logger {
	mu.RLock()
	defer mu.RUnlock()
	return logger
}

// Register adds a named provider to the global registry. It is intended
// to be called from provider init() functions.
func Register(name string, p Provider) {
	mu.Lock()
	defer mu.Unlock()
	providers[name] = p
}

// Providers returns a copy of all registered providers.
func Providers() map[string]Provider {
	mu.RLock()
	defer mu.RUnlock()
	m := make(map[string]Provider, len(providers))
	maps.Copy(m, providers)
	return m
}

// Get returns a registered provider by name, or nil if not found.
func Get(name string) Provider {
	mu.RLock()
	defer mu.RUnlock()
	return providers[name]
}
