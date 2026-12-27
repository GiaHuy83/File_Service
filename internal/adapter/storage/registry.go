package storage

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"file-service/internal/domain"
)

// Registry is the Factory that resolves StorageProvider adapters dynamically by name
// (e.g. "r2", "supabase"), enabling seamless coexistence of files across providers.
type Registry struct {
	mu              sync.RWMutex
	providers       map[string]domain.StorageProvider
	defaultProvider string
}

func NewRegistry(defaultProvider string) *Registry {
	return &Registry{
		providers:       make(map[string]domain.StorageProvider),
		defaultProvider: strings.ToLower(strings.TrimSpace(defaultProvider)),
	}
}

func (r *Registry) Register(p domain.StorageProvider) error {
	if p == nil {
		return fmt.Errorf("cannot register nil storage provider")
	}
	name := strings.ToLower(strings.TrimSpace(p.Name()))
	if name == "" {
		return fmt.Errorf("provider name cannot be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[name] = p
	return nil
}

func (r *Registry) Unregister(name string) {
	key := strings.ToLower(strings.TrimSpace(name))
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.providers, key)
	if r.defaultProvider == key {
		r.defaultProvider = ""
		if len(r.providers) > 0 {
			names := make([]string, 0, len(r.providers))
			for k := range r.providers {
				names = append(names, k)
			}
			sort.Strings(names)
			r.defaultProvider = names[0]
		}
	}
}

func (r *Registry) SetDefault(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaultProvider = strings.ToLower(strings.TrimSpace(name))
}

func (r *Registry) DefaultName() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.defaultProvider
}

// Get resolves an exact provider by name (used when reading/confirming/deleting existing files).
func (r *Registry) Get(name string) (domain.StorageProvider, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	r.mu.RLock()
	p, ok := r.providers[key]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %q", domain.ErrProviderNotFound, name)
	}
	return p, nil
}

// ResolveForUpload selects the requested provider if provided, otherwise falls back
// to the configured default provider (or the first enabled provider).
func (r *Registry) ResolveForUpload(requested string) (domain.StorageProvider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if req := strings.ToLower(strings.TrimSpace(requested)); req != "" {
		p, ok := r.providers[req]
		if !ok {
			return nil, fmt.Errorf("%w: %q", domain.ErrProviderNotFound, requested)
		}
		return p, nil
	}
	if r.defaultProvider != "" {
		if p, ok := r.providers[r.defaultProvider]; ok {
			return p, nil
		}
	}
	// Fallback to deterministic sorted first enabled provider if default is not enabled
	if len(r.providers) > 0 {
		names := make([]string, 0, len(r.providers))
		for k := range r.providers {
			names = append(names, k)
		}
		sort.Strings(names)
		return r.providers[names[0]], nil
	}
	return nil, fmt.Errorf("%w: no storage providers are enabled", domain.ErrProviderNotFound)
}

func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.providers))
	for k := range r.providers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
