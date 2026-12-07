package store

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
)

var t0 = time.Date(2026, 11, 12, 10, 0, 0, 123456789, time.UTC)

func newDir(t *testing.T) (*RunDir, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(t0)
	d, err := Create(t.TempDir(), core.RunID("0b9e4c1a7d2f4e6b9a1c3d5e7f901234"), clk)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, clk
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make(
		[]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestEventsSeq(t *testing.T) {
	d, clk := newDir(t)
	first, err := d.Append("", event.RunCreated{LogV: 1})
	if err != nil {
		t.Fatal(err)
	}
	// The stamped event comes back for the caller to fold.
	if first.Seq != 1 || first.TS.Format(time.RFC3339Nano) != "2026-11-12T10:00:00.123456789Z" {
		t.Errorf("stamped event = %+v", first)
	}
	clk.Advance(time.Second)
	if e, err := d.Append("a@1", event.NodeRunStarted{}); err != nil || e.Seq != 2 || e.NR != "a@1" {
		t.Fatalf("%+v %v", e, err)
	}
	clk.Advance(time.Second)
	if _, err := d.Append("", event.RunFinished{State: core.StateDone}); err != nil {
		t.Fatal(err)
	}
	lines := readLines(t, filepath.Join(d.Path, "events.jsonl"))
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3", len(lines))
	}
	wantTypes := []string{"RunCreated", "NodeRunStarted", "RunFinished"}
	wantTS := []string{
		"2026-11-12T10:00:00.123456789Z",
		"2026-11-12T10:00:01.123456789Z",
		"2026-11-12T10:00:02.123456789Z",
	}
	for i, ln := range lines {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("line %d invalid JSON: %v", i, err)
		}
		var seq int
		_ = json.Unmarshal(m["seq"], &seq)
		if seq != i+1 {
			t.Errorf("line %d seq = %d", i, seq)
		}
		var typ, ts string
		_ = json.Unmarshal(m["type"], &typ)
		_ = json.Unmarshal(m["ts"], &ts)
		if typ != wantTypes[i] {
			t.Errorf("line %d type = %q", i, typ)
		}
		if ts != wantTS[i] {
			t.Errorf("line %d ts = %q, want %q", i, ts, wantTS[i])
		}
		_, hasNR := m["nr"]
		if hasNR != (i == 1) {
			t.Errorf("line %d nr present = %v", i, hasNR)
		}
	}
	if !strings.Contains(lines[1], `"nr":"a@1"`) {
		t.Errorf("line 2 lacks nr: %s", lines[1])
	}
}

func TestEventsConcurrent(t *testing.T) {
	d, _ := newDir(t)
	const n = 50
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.Append("", event.NodeExpanded{Node: "n", Count: i}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	lines := readLines(t, filepath.Join(d.Path, "events.jsonl"))
	if len(lines) != n {
		t.Fatalf("lines = %d", len(lines))
	}
	for i, ln := range lines {
		var e struct{ Seq int }
		if err := json.Unmarshal([]byte(ln), &e); err != nil || e.Seq != i+1 {
			t.Fatalf("line %d: seq %d err %v", i, e.Seq, err)
		}
	}
}

func TestEventAfterClose(t *testing.T) {
	d, _ := newDir(t)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Append("", event.NodeRunStarted{}); err == nil {
		t.Fatal("Append after Close: want error")
	}
	if err := d.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestCreateLayout(t *testing.T) {
	root := t.TempDir()
	id := core.RunID("abc")
	d, err := Create(root, id, clock.NewFake(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if want := filepath.Join(root, "runs", "abc"); d.Path != want {
		t.Errorf("Path = %q, want %q", d.Path, want)
	}
	for _, sub := range []string{"items", "logs"} {
		if fi, err := os.Stat(filepath.Join(d.Path, sub)); err != nil || !fi.IsDir() {
			t.Errorf("%s missing: %v", sub, err)
		}
	}
	if _, err := Create(root, id, clock.NewFake(t0)); err == nil {
		t.Error("Create of existing run dir: want error")
	}
}

func TestCreateRejectsBadID(t *testing.T) {
	for _, id := range []string{"", "..", "a/b", "../x", "."} {
		if _, err := Create(t.TempDir(), core.RunID(id), clock.NewFake(t0)); err == nil {
			t.Errorf("Create(%q): want error", id)
		}
	}
}

func TestWriteItems(t *testing.T) {
	d, _ := newDir(t)
	in := []core.Item{
		{
			Data: json.RawMessage(`{"x":1}`),
			Meta: core.ItemMeta{ID: "a@1/out/0", Run: "r", Node: "a", Port: "out", Index: 0, TS: t0},
		},
		{
			Data:  json.RawMessage(`"hi <&>"`),
			Files: []core.FileRef{{Name: "f", Path: "/tmp/view", SHA256: "ab", Size: 3}},
			Meta:  core.ItemMeta{ID: "a@1/out/1", Run: "r", Node: "a", Port: "out", Index: 1, TS: t0},
		},
	}
	if err := d.WriteItems("a@1", "out", in); err != nil {
		t.Fatal(err)
	}
	lines := readLines(t, filepath.Join(d.Path, "items", "a@1", "out.jsonl"))
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	if strings.Contains(lines[1], "\\u003c") {
		t.Errorf("HTML escaped: %s", lines[1])
	}
	for i, ln := range lines {
		var got core.Item
		if err := json.Unmarshal([]byte(ln), &got); err != nil {
			t.Fatal(err)
		}
		want := in[i]
		if string(got.Data) != string(want.Data) || got.Meta.ID != want.Meta.ID || !got.Meta.TS.Equal(want.Meta.TS) {
			t.Errorf("item %d = %+v, want %+v", i, got, want)
		}
		if len(got.Files) != len(want.Files) {
			t.Errorf("item %d files = %v", i, got.Files)
		}
		for _, f := range got.Files {
			if f.Path != "" {
				t.Errorf("item %d stored Path %q; must be stripped", i, f.Path)
			}
		}
	}
	if in[1].Files[0].Path != "/tmp/view" {
		t.Error("WriteItems mutated caller's items")
	}
}

func TestWriteItemsEmpty(t *testing.T) {
	d, _ := newDir(t)
	if err := d.WriteItems("a@1", "out", nil); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(d.Path, "items", "a@1", "out.jsonl"))
	if err != nil || fi.Size() != 0 {
		t.Fatalf("want empty file, got %v %v", fi, err)
	}
}

func TestBadNames(t *testing.T) {
	d, _ := newDir(t)
	for _, n := range []string{"", "..", "a/b", `a\b`, "../x"} {
		if err := d.WriteItems(n, "out", nil); err == nil {
			t.Errorf("WriteItems nr %q: want error", n)
		}
		if err := d.WriteItems("a@1", n, nil); err == nil {
			t.Errorf("WriteItems port %q: want error", n)
		}
		if _, _, err := d.Logs(n); err == nil {
			t.Errorf("Logs %q: want error", n)
		}
		if err := d.WriteJSON(n, 1); err == nil {
			t.Errorf("WriteJSON %q: want error", n)
		}
	}
}

func TestLogs(t *testing.T) {
	d, _ := newDir(t)
	o, e, err := d.Logs("a@1")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(o, "out-bytes")
	fmt.Fprint(e, "err-bytes")
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a@1.out.log": "out-bytes", "a@1.err.log": "err-bytes"} {
		b, err := os.ReadFile(filepath.Join(d.Path, "logs", name))
		if err != nil || string(b) != want {
			t.Errorf("%s = %q %v", name, b, err)
		}
	}
}

func noTmp(t *testing.T, dir string) {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if len(m) != 0 {
		t.Errorf("leftover temp files: %v", m)
	}
}

func TestWriteJSONAtomic(t *testing.T) {
	d, _ := newDir(t)
	if err := d.WriteJSON("run.json", map[string]int{"v": 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteJSON("run.json", map[string]int{"v": 2}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d.Path, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]int
	if err := json.Unmarshal(b, &got); err != nil || got["v"] != 2 {
		t.Fatalf("run.json = %q (%v)", b, err)
	}
	noTmp(t, d.Path)
}

func TestWriteJSONFailureKeepsOldAndNoTmp(t *testing.T) {
	d, _ := newDir(t)
	if err := d.WriteJSON("run.json", map[string]int{"v": 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteJSON("run.json", make(chan int)); err == nil {
		t.Fatal("want marshal error")
	}
	b, _ := os.ReadFile(filepath.Join(d.Path, "run.json"))
	if string(b) != "{\"v\":1}\n" {
		t.Errorf("run.json = %q, old value lost", b)
	}
	noTmp(t, d.Path)
}

// TestStore_EventsAppendOnly (invariant 4): every append leaves the bytes
// already in events.jsonl as they were and never shrinks the file.
func TestStore_EventsAppendOnly(t *testing.T) {
	d, _ := newDir(t)
	path := filepath.Join(d.Path, "events.jsonl")
	var prev []byte
	for i := 0; i < 100; i++ {
		var p event.Payload = event.NodeExpanded{Node: "n", Count: i}
		switch i {
		case 0:
			p = event.RunCreated{LogV: 1}
		case 99:
			p = event.RunFinished{State: core.StateDone}
		}
		if _, err := d.Append("", p); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		cur, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(cur) <= len(prev) || !strings.HasPrefix(string(cur), string(prev)) {
			t.Fatalf("append %d rewrote or shrank the log: %d bytes after %d", i, len(cur), len(prev))
		}
		prev = cur
	}
}
