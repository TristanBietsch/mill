package engine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/engine"
	"github.com/TristanBietsch/mill/internal/errs"
)

// fanInMMD and fanInLua: src emits N items, mid is a batch node (every mid
// item has all N src items as parents), work is an each node that reads the
// lineage.
const fanInMMD = `%% mill: 1
flowchart TD
    src
    mid
    work
    sum
    src --> mid
    mid --> work
    src -.-> work
    work --> sum
`

const fanInLua = `return {
  pipeline = { outputs = { got = "${{ nodes.work.items }}" } },
  nodes = {
    src = { uses = "src" },
    mid = { uses = "mid" },
    work = {
      uses = "work",
      mode = "each",
      concurrency = 8,
      with = { i = "${{ item.n }}", src = "${{ nodes.src.item }}", mid = "${{ nodes.mid.item }}" },
    },
    sum = { uses = "sum" },
  },
}
`

func fanInParts(n int) reg {
	return reg{
		"src": seq(n),
		"mid": fn(func(_ context.Context, _ map[string]any, in []json.RawMessage) ([]json.RawMessage, error) {
			return in, nil
		}),
		"work": fn(func(_ context.Context, with map[string]any, _ []json.RawMessage) ([]json.RawMessage, error) {
			b, err := json.Marshal(with)
			return []json.RawMessage{b}, err
		}),
		"sum": emitPart(),
	}
}

// Downstream of a batch node, nodes.src.item is the first parent (BFS order)
// for every item and nodes.mid.item is the item itself. The expected values
// were recorded from the walk before the fix and must not change.
func TestLineage_FanInResultUnchanged(t *testing.T) {
	const n = 6
	parts := fanInParts(n)
	res := runEngine(t, context.Background(), compile(t, parts, fanInMMD, fanInLua), opts(t, parts, clock.Real{}))
	if res.Err != nil {
		t.Fatal(errs.Human(res.Err))
	}
	got, _ := json.Marshal(res.Outputs["got"])
	want := "["
	for i := range n {
		if i > 0 {
			want += ","
		}
		want += fmt.Sprintf(`{"i":%d,"mid":{"n":%d},"src":{"n":0}}`, i, i)
	}
	want += "]"
	if string(got) != want {
		t.Errorf("lineage output changed:\n got %s\nwant %s", got, want)
	}
}

const chainMMD = `%% mill: 1
flowchart TD
    src
    a
    b
    sum
    src --> a
    a --> b
    b --> sum
`

const chainLua = `return {
  nodes = {
    src = { uses = "src" },
    a = { uses = "work", mode = "each", concurrency = 8, with = { n = "${{ item.n }}" } },
    b = { uses = "work", mode = "each", concurrency = 8, with = { n = "${{ item.n }}" } },
    sum = { uses = "sum" },
  },
}
`

// BenchmarkEngine_EachChain runs src(N) -> each -> each: 2N node-runs, each
// item with one parent. The actor's work is then linear in N unless the
// event fold or the scheduler scans every node-run or waiter per event.
func BenchmarkEngine_EachChain(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			parts := fanInParts(n)
			g := compile(b, parts, chainMMD, chainLua)
			for b.Loop() {
				res := engine.Run(context.Background(), g, engine.Options{
					Parts: parts, Clock: clock.Real{}, StoreRoot: b.TempDir(), Sched: engine.NewScheduler(),
				})
				if res.Err != nil {
					b.Fatal(errs.Human(res.Err))
				}
			}
		})
	}
}

// BenchmarkLineage_FanIn runs src(N) -> mid (batch) -> work (each, N runs).
// Lineage used to cost O(N) per each-run on the actor goroutine, O(N^2) in
// all; N=1000 and N=10000 show the growth.
func BenchmarkLineage_FanIn(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			parts := fanInParts(n)
			g := compile(b, parts, fanInMMD, fanInLua)
			for b.Loop() {
				res := engine.Run(context.Background(), g, engine.Options{
					Parts: parts, Clock: clock.Real{}, StoreRoot: b.TempDir(), Sched: engine.NewScheduler(),
				})
				if res.Err != nil {
					b.Fatal(errs.Human(res.Err))
				}
			}
		})
	}
}
