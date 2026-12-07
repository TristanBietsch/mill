package parthost_test

import (
	"context"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

var _ pipeline.PartSet = (*parthost.Registry)(nil)

func fake(id string) partproto.Part {
	return partproto.Batch(partproto.Manifest{ID: id, Out: []string{"true", "false"}},
		func(context.Context, *partproto.NodeCtx, []core.Item) error { return nil })
}

func TestRegistry(t *testing.T) {
	r := parthost.New()
	r.Register("if", fake("if"))
	r.Register("a", fake("a"))
	m, ok := r.Manifest("if")
	if !ok || m.ID != "if" || !m.HasPort("false") || m.HasPort("out") {
		t.Fatalf("Manifest(if) = %+v, %v", m, ok)
	}
	if _, ok := r.Manifest("http"); ok {
		t.Fatal("Manifest(http) ok")
	}
	if got, ok := r.Lookup("if"); !ok || got.Describe().ID != "if" {
		t.Fatalf("Lookup(if) = %v, %v", got, ok)
	}
	if _, ok := r.Lookup("http"); ok {
		t.Fatal("Lookup(http) ok")
	}
	if ids := r.IDs(); len(ids) != 2 || ids[0] != "a" || ids[1] != "if" {
		t.Fatalf("IDs() = %v, want sorted", ids)
	}
}
