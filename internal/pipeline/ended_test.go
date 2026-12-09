package pipeline_test

import (
	"testing"

	"github.com/TristanBietsch/mill/internal/pipeline"
)

// A port drawn to an end stadium is read by the diagram: no M3030.
func TestUnconnected_PortToEnd(t *testing.T) {
	g := mustMM(t, "    a --> t{t}\n    t -->|true| b\n    t -->|false| done([done])\n",
		`return { nodes = { a = { uses = "sh" }, t = { uses = "if", with = { cond = "${{ item }}" } }, b = { uses = "sh" } } }`)
	if w := pipeline.Unconnected(g); len(w) != 0 {
		t.Errorf("warnings = %v", w)
	}
}
