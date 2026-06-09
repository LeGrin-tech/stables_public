package providers

import (
	"sort"
	"sync"
)

// Registry holds registered subscription providers keyed by name.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]SubProvider
}

// NewRegistry creates an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{providers: make(map[string]SubProvider)}
}

// Register adds a subscription provider to the registry.
func (r *Registry) Register(p SubProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.Name()] = p
}

// Get returns a provider by name, or nil if not found.
func (r *Registry) Get(name string) SubProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.providers[name]
}

// All returns all registered providers in deterministic (sorted by name) order.
func (r *Registry) All() []SubProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]SubProvider, 0, len(r.providers))
	for _, p := range r.providers {
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name() < result[j].Name()
	})
	return result
}
