// Package parthost holds the part registry (L5). The composition root
// registers built-ins; there is no init() registration.
package parthost

import (
	"sort"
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

// Register adds p under id, replacing any earlier part with that id. The
// part is wrapped with Guard.
func (r *Registry) Register(id string, p partproto.Part) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parts[id] = Guard(p)
}

// Lookup returns the guarded part registered under id.
func (r *Registry) Lookup(id string) (partproto.Part, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parts[id]
	return p, ok
}

// Manifest returns the manifest of the part registered under id. It
// implements pipeline.PartSet.
func (r *Registry) Manifest(id string) (partproto.Manifest, bool) {
	p, ok := r.Lookup(id)
	if !ok {
		return partproto.Manifest{}, false
	}
	return p.Describe(), true
}

// IDs returns the registered part ids, sorted. It implements
// pipeline.PartSet.
func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.parts))
	for id := range r.parts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
