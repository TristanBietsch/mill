package cli

import (
	"strconv"
	"strings"
	"testing"

	millcore "github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

// A warning before the run starts draws the diagram once; RunCreated erases
// it before drawing again, so the rows stay in place.
func TestLive_WarningBeforeRun(t *testing.T) {
	l, buf := newTestLive(t, "%% mill: 1\nflowchart TD\n    a\n", false)
	if _, err := l.progress.Write([]byte("warning: setting\n")); err != nil {
		t.Fatal(err)
	}
	rows := l.drawn
	l.event(ev("", event.RunCreated{}))
	if !strings.Contains(buf.String(), "\x1b["+strconv.Itoa(rows)+"A\x1b[J") {
		t.Errorf("RunCreated did not erase the first drawing:\n%q", buf.String())
	}
}

// When the run ends, nodes that never ran show skipped, not queued.
func TestLive_RunFinished(t *testing.T) {
	l, _ := newTestLive(t, "%% mill: 1\nflowchart TD\n    a --> b\n", false)
	l.event(ev("", event.RunCreated{}))
	l.event(ev("a@1", event.NodeRunCreated{Node: "a"}))
	l.event(ev("a@1", event.NodeRunStarted{}))
	l.event(ev("", event.RunFinished{State: millcore.StateCancelled}))
	if l.shown["a"] != render.Skipped || l.shown["b"] != render.Skipped {
		t.Errorf("shown = %v, want a and b skipped", l.shown)
	}
}

// Items on the same terminal as the diagram go above it, line by line.
func TestRun_LiveItemsOnTerminal(t *testing.T) {
	oldErr, oldOut := stderrSize, stdoutTTY
	stderrSize = func(core.IO) (int, int, bool) { return 100, 40, true }
	stdoutTTY = func(core.IO) bool { return true }
	t.Cleanup(func() { stderrSize, stdoutTTY = oldErr, oldOut })
	t.Setenv("MILL_DATA_DIR", t.TempDir())
	code, out, _ := runMain(t, "run", "../../../examples/demo.mmd", "--input", "pause=0")
	if code != 0 || strings.Count(out, `{"kept":`) != 3 {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
}
