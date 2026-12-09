package engine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/partproto"
)

// A start's successor that also reads a branch is skipped when that branch
// is not taken, like any node: the start adds the run's items, it does not
// keep the node alive (spec §7.4). A plain start successor still runs.
func TestEngine_StartSuccessorSkippedWithItsInputs(t *testing.T) {
	calls := 0
	var mu sync.Mutex
	ran := map[string]bool{}
	see := func(name string) partproto.Part {
		return fakePart(func(context.Context, fakeCall) (fakeResult, error) {
			mu.Lock()
			defer mu.Unlock()
			ran[name] = true
			return fakeResult{}, nil
		})
	}
	parts := reg{"emit": emitPart(`{"n":2}`), "even": evenPart(&calls), "a": see("a"), "b": see("b")}
	g := compile(t, parts, `%% mill: 1
flowchart TD
    start([start]) --> src
    start --> joined
    start --> plain
    src --> split{split}
    split -->|odd| joined
    split -->|even| done([done])
`, `return {
  nodes = {
    src = { uses = "emit" },
    split = { uses = "even", with = { n = "${{ item.n }}" } },
    joined = { uses = "a" },
    plain = { uses = "b" },
  },
}
`)
	o := opts(t, parts, clock.Real{})
	o.Stdin = []json.RawMessage{json.RawMessage(`{"x":1}`)}
	res := runEngine(t, context.Background(), g, o)
	if res.Err != nil || res.State != core.StateDone {
		t.Fatalf("state %s err %v", res.State, res.Err)
	}
	if want := map[string]bool{"b": true}; fmt.Sprint(ran) != fmt.Sprint(want) {
		t.Errorf("ran %v, want only plain (b): joined reads a branch not taken", ran)
	}
	for _, e := range readEvents(t, res.Dir) {
		if e.Type == "NodeRunSkipped" && e.NR == "joined@1" {
			return
		}
	}
	t.Error("joined has no NodeRunSkipped event")
}
