package engine_test

import (
	"context"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	coreevent "github.com/TristanBietsch/mill/internal/core/event"
)

// An observer that panics is a broken display, not a failed run.
func TestOnEvent_PanicDoesNotFailRun(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	parts := realParts(clk)
	g := compile(t, parts, "%% mill: 1\nflowchart TD\n    a\n", `return { nodes = { a = { uses = "sh", with = { run = "echo 1" } } } }`)
	o := opts(t, parts, clk)
	o.OnEvent = func(coreevent.Event) { panic("display broke") }
	if res := runEngine(t, context.Background(), g, o); res.State != core.StateDone {
		t.Fatalf("state = %s, err = %v", res.State, res.Err)
	}
}
