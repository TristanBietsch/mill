package fold_test

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/core/fold"
)

// manyRuns is a log with n node-runs of one each node, created, started and
// finished, then the run finished.
func manyRuns(n int) []event.Event {
	steps := []step{created, {"", event.NodeExpanded{Node: "w", Count: n}}}
	for i := range n {
		nr := fmt.Sprintf("w[%d]@1", i)
		steps = append(steps, step{nr, mk("w", intp(i))}, step{nr, event.NodeRunStarted{}}, step{nr, done})
	}
	return log(append(steps, finished)...)
}

// ApplyInPlace gives the state Apply gives, event by event, and an event it
// refuses leaves the state as it was.
func TestApplyInPlace_EqualsApply(t *testing.T) {
	evs := manyRuns(20)
	var viaApply, viaInPlace fold.Run
	for _, e := range evs {
		var err error
		if viaApply, err = fold.Apply(viaApply, e); err != nil {
			t.Fatal(err)
		}
		if err = fold.ApplyInPlace(&viaInPlace, e); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(viaApply, viaInPlace) {
			t.Fatalf("after event %d:\n Apply        %+v\n ApplyInPlace %+v", e.Seq, viaApply, viaInPlace)
		}
	}

	var r fold.Run
	for _, e := range evs[:5] {
		if err := fold.ApplyInPlace(&r, e); err != nil {
			t.Fatal(err)
		}
	}
	seq, runs := r.Seq, maps.Clone(r.NodeRuns)
	bad := event.Event{Seq: r.Seq + 1, NR: "w[0]@1", Payload: event.NodeRunFinished{State: core.StateSkipped}}
	if err := fold.ApplyInPlace(&r, bad); err == nil {
		t.Fatal("an illegal event was accepted")
	}
	if r.Seq != seq || !reflect.DeepEqual(r.NodeRuns, runs) {
		t.Errorf("a refused event changed the state: %+v", r)
	}
}

// BenchmarkApply_NodeRuns folds n node-runs: Apply clones the node-run map
// on every event; ApplyInPlace does not.
func BenchmarkApply_NodeRuns(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		evs := manyRuns(n)
		b.Run(fmt.Sprintf("Apply/N=%d", n), func(b *testing.B) {
			for b.Loop() {
				var r fold.Run
				for _, e := range evs {
					var err error
					if r, err = fold.Apply(r, e); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
		b.Run(fmt.Sprintf("ApplyInPlace/N=%d", n), func(b *testing.B) {
			for b.Loop() {
				var r fold.Run
				for _, e := range evs {
					if err := fold.ApplyInPlace(&r, e); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
