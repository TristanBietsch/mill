package engine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
)

const emptyOutputsHead = `mill: 1
name: emptyout
nodes:
  a: {uses: emit0}
  b: {uses: emit1}
outputs:
`

// An output that fails only because it reads an empty node is null (spec
// §15.8).
func TestEngine_OutputReadingOnlyEmptyNodeIsNull(t *testing.T) {
	parts := reg{"emit0": emitPart(), "emit1": emitPart(`{"y":"s"}`)}
	g := compile(t, parts, emptyOutputsHead+"  only_a: ${{ nodes.a.item.x }}\n")
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if v, ok := res.Outputs["only_a"]; !ok || v != nil {
		t.Errorf("only_a = %#v, want null", v)
	}
}

// An output that also reads a node with items keeps its error.
func TestEngine_OutputMixingEmptyAndFullNodeErrors(t *testing.T) {
	parts := reg{"emit0": emitPart(), "emit1": emitPart(`{"y":"s"}`)}
	g := compile(t, parts, emptyOutputsHead+"  both: ${{ nodes.a.item.x + nodes.b.item.y }}\n")
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if res.Err == nil || !strings.Contains(res.Err.Error(), `output "both"`) {
		t.Errorf("err = %v, want an error naming output \"both\"", res.Err)
	}
}
