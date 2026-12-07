package engine

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/expr"
)

// lineageRef is the lineage walk as it was before the per-node-run cache:
// one breadth-first walk per item. It is the oracle for the cached one.
func lineageRef(byID map[string]core.Item, nodes map[string]expr.NodeVars, it core.Item) map[string]expr.NodeVars {
	if it.Meta.ID == "" {
		return nodes
	}
	const maxWalk = 10_000
	out := maps.Clone(nodes)
	seen := map[string]bool{}
	queue := []string{it.Meta.ID}
	for walked := 0; len(queue) > 0 && walked < maxWalk; walked++ {
		id := queue[0]
		queue = queue[1:]
		anc, ok := byID[id]
		if !ok {
			continue
		}
		if node := anc.Meta.Node; !seen[node] {
			seen[node] = true
			if decoded, err := decodeAll([]core.Item{anc}); err == nil {
				nv := out[node]
				nv.Item = decoded[0]
				out[node] = nv
			}
		}
		queue = append(queue, anc.Meta.Parents...)
	}
	return out
}

// fakeStore adds a node-run's items the way storeItems does: one shared
// parents slice and one shared ancestry.
func (a *actor) fakeStore(node string, n int, parents []string) []core.Item {
	shared := &ancestry{parents: parents}
	items := make([]core.Item, n)
	for i := range items {
		id := fmt.Sprintf("%s@1/out/%d", node, i)
		items[i] = core.Item{
			Data: fmt.Appendf(nil, `{"n":%d,"node":%q}`, i, node),
			Meta: core.ItemMeta{ID: id, Node: node, Port: "out", Index: i, Parents: parents},
		}
		a.byID[id], a.anc[id] = items[i], shared
	}
	return items
}

func ids(items []core.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Meta.ID
	}
	return out
}

func newTestActor() *actor {
	return &actor{byID: map[string]core.Item{}, anc: map[string]*ancestry{}}
}

// Same lineage as the per-item walk, for a fan-in, a chain of batch nodes,
// a diamond, partial parents and an item that is not stored.
func TestLineage_CachedEqualsPerItemWalk(t *testing.T) {
	a := newTestActor()
	src := a.fakeStore("src", 5, nil)
	mid := a.fakeStore("mid", 5, ids(src))                           // fan-in: every item has all 5 parents
	left := a.fakeStore("left", 3, ids(mid[2:]))                     // partial parents
	right := a.fakeStore("right", 3, ids(mid[:2]))                   // another branch off mid
	join := a.fakeStore("join", 4, append(ids(left), ids(right)...)) // diamond
	last := a.fakeStore("last", 2, ids(join))
	nodes := map[string]expr.NodeVars{"src": {}, "other": {Item: "keep"}}

	var all []core.Item
	for _, p := range [][]core.Item{src, mid, left, right, join, last} {
		all = append(all, p...)
	}
	all = append(all, core.Item{Data: []byte(`1`), Meta: core.ItemMeta{ID: "ghost/0", Node: "ghost"}}, core.Item{})
	for _, it := range all {
		want := lineageRef(a.byID, nodes, it)
		for range 2 { // the second call uses the cache
			if got := a.lineage(nodes, it); !reflect.DeepEqual(got, want) {
				t.Fatalf("lineage(%q):\n got %v\nwant %v", it.Meta.ID, got, want)
			}
		}
	}
}

// BenchmarkLineage_Walk calls lineage once per item of a batch node's N
// items, as expand does for an each node: "cached" is the shipped code,
// "per-item" the walk it replaced.
func BenchmarkLineage_Walk(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		a := newTestActor()
		src := a.fakeStore("src", n, nil)
		mid := a.fakeStore("mid", n, ids(src))
		nodes := map[string]expr.NodeVars{}
		b.Run(fmt.Sprintf("per-item/N=%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, it := range mid {
					lineageRef(a.byID, nodes, it)
				}
			}
		})
		b.Run(fmt.Sprintf("cached/N=%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, an := range a.anc {
					an.walked = false // a cold cache each round: one walk per node-run
				}
				for _, it := range mid {
					a.lineage(nodes, it)
				}
			}
		})
	}
}
