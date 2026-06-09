package routing

import "sync"

// DisabledSet tracks manually disabled providers.
type DisabledSet struct {
	mu       sync.RWMutex
	disabled map[string]bool
}

// NewDisabledSet creates an empty disabled set.
func NewDisabledSet() *DisabledSet {
	return &DisabledSet{disabled: make(map[string]bool)}
}

// Disable marks a provider as disabled.
func (d *DisabledSet) Disable(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.disabled[name] = true
}

// Enable removes the disabled mark from a provider.
func (d *DisabledSet) Enable(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.disabled, name)
}

// IsDisabled returns true if the provider is manually disabled.
func (d *DisabledSet) IsDisabled(name string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.disabled[name]
}
