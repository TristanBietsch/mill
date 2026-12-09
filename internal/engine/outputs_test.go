package engine_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
)

const emptyOutputsMMD = `%% mill: 1
flowchart TD
    a
    b
    done([done])
    a --> done
    b --> done
`

// emptyOutputsLua takes the outputs table.
const emptyOutputsLua = `return {
  pipeline = { outputs = { %s } },
  nodes = { a = { uses = "emit0" }, b = { uses = "emit1" } },
}
`

// An output that fails only because it reads an empty node is null (spec
// §15.8).
func TestEngine_OutputReadingOnlyEmptyNodeIsNull(t *testing.T) {
	parts := reg{"emit0": emitPart(), "emit1": emitPart(`{"y":"s"}`)}
	g := compile(t, parts, emptyOutputsMMD, fmt.Sprintf(emptyOutputsLua, `only_a = "${{ nodes.a.item.x }}"`))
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
	g := compile(t, parts, emptyOutputsMMD, fmt.Sprintf(emptyOutputsLua, `both = "${{ nodes.a.item.x + nodes.b.item.y }}"`))
	res := runEngine(t, context.Background(), g, opts(t, parts, clock.Real{}))
	if res.Err == nil || !strings.Contains(res.Err.Error(), `output "both"`) {
		t.Errorf("err = %v, want an error naming output \"both\"", res.Err)
	}
}
