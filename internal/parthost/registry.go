// Package parthost holds the part registry (L5). The composition root
// registers built-ins; there is no init() registration.
package parthost

import (
	"sync"

	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

var _ pipeline.PartSet = (*Registry)(nil)

// Registry maps part ids to parts. Safe for concurrent use.
type Registry struct {
	mu    sync.RWMutex
	parts map[string]partproto.Part
}

// New returns an empty Registry.
func New() *Registry { return &Registry{parts: map[string]partproto.Part{}} }

// Register adds p under id, replacing any earlier part with that id.
func (r *Registry) Register(id string, p partproto.Part) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parts[id] = p
}

// Lookup returns the part registered under id.
func (r *Registry) Lookup(id string) (partproto.Part, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parts[id]
	return p, ok
}

// Known reports whether id is registered. It implements pipeline.PartSet.
func (r *Registry) Known(id string) bool {
	_, ok := r.Lookup(id)
	return ok
}
