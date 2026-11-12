package parthost_test

import (
	"context"
	"testing"

	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/partproto"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

var _ pipeline.PartSet = (*parthost.Registry)(nil)

type fake struct{ id int }

func (*fake) Run(context.Context, partproto.Call) (partproto.Result, error) {
	return partproto.Result{}, nil
}

func TestRegistry(t *testing.T) {
	r := parthost.New()
	f := &fake{id: 1}
	r.Register("sh", f)
	if !r.Known("sh") {
		t.Fatal("Known(sh) = false")
	}
	if r.Known("http") {
		t.Fatal("Known(http) = true")
	}
	got, ok := r.Lookup("sh")
	if !ok || got != partproto.Part(f) {
		t.Fatalf("Lookup(sh) = %v, %v", got, ok)
	}
	if _, ok := r.Lookup("http"); ok {
		t.Fatal("Lookup(http) ok")
	}
}
