//go:build unix

package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
)

// Error paths of RunDir that a plain filesystem can produce: a file where a
// directory belongs, a directory where a file belongs, a read-only parent, a
// closed log. Paths that need a failing disk (chmod, write, fsync and rename
// errors on a healthy file) are not covered: they need fault injection.

func wantM2003(t *testing.T, what string, err error) {
	t.Helper()
	if e, ok := errs.As(err); !ok || e.Code != "M2003" || e.Where.File == "" {
		t.Fatalf("%s: err = %v, want M2003 with a path", what, err)
	}
}

func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // a read-only directory for the test
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // restore so TempDir can clean up
}

func TestCreate_RootIsAFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Create(root, core.RunID("0b9e4c1a7d2f4e6b9a1c3d5e7f901234"), clock.NewFake(t0))
	wantM2003(t, "Create under a file", err)
}

func TestCreate_RunDirExists(t *testing.T) {
	root := t.TempDir()
	id := core.RunID("0b9e4c1a7d2f4e6b9a1c3d5e7f901234")
	d, err := Create(root, id, clock.NewFake(t0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	_, err = Create(root, id, clock.NewFake(t0))
	wantM2003(t, "second Create", err)
}

func TestCreate_RunsDirReadOnly(t *testing.T) {
	root := t.TempDir()
	d, err := Create(root, core.RunID("0b9e4c1a7d2f4e6b9a1c3d5e7f901234"), clock.NewFake(t0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	readOnly(t, filepath.Join(root, "runs"))
	_, err = Create(root, core.RunID("1b9e4c1a7d2f4e6b9a1c3d5e7f901234"), clock.NewFake(t0))
	wantM2003(t, "Create in a read-only runs/", err)
}

func TestMkdirAll_ParentReadOnly(t *testing.T) {
	root := t.TempDir()
	readOnly(t, root)
	wantM2003(t, "mkdirAll in a read-only dir", mkdirAll(filepath.Join(root, "a", "b")))
}

func TestAppend_Errors(t *testing.T) {
	d, _ := newDir(t)
	// Close the file under the RunDir: the next write fails with M2003, and
	// the seq does not advance.
	if err := d.events.Close(); err != nil {
		t.Fatal(err)
	}
	before := d.seq
	_, err := d.Append("", event.NodeRunStarted{})
	wantM2003(t, "Append to a closed log", err)
	if d.seq != before {
		t.Errorf("seq moved from %d to %d on a failed write", before, d.seq)
	}
}

func TestClose_SyncFails(t *testing.T) {
	d, _ := newDir(t)
	if err := d.events.Close(); err != nil {
		t.Fatal(err)
	}
	wantM2003(t, "Close with a closed log", d.Close())
	if err := d.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}

func TestWriteItems_Errors(t *testing.T) {
	d, _ := newDir(t)

	// An item whose Data is not JSON cannot be encoded.
	err := d.WriteItems("a@1", "out", []core.Item{{Data: json.RawMessage(`{`)}})
	if err == nil {
		t.Error("invalid item data: want an error")
	}

	// A directory where the port file belongs.
	if err := os.MkdirAll(filepath.Join(d.Path, "items", "b@1", "out.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	wantM2003(t, "port file is a directory", d.WriteItems("b@1", "out", nil))

	// A file where the node run's directory belongs.
	if err := os.WriteFile(filepath.Join(d.Path, "items", "c@1"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wantM2003(t, "node run dir is a file", d.WriteItems("c@1", "out", nil))
}

func TestLogs_Errors(t *testing.T) {
	d, _ := newDir(t)
	for _, tc := range []struct{ nr, blocked string }{
		{"a@1", "a@1.out.log"}, // stdout log cannot open
		{"b@1", "b@1.err.log"}, // stderr log cannot open; stdout is closed again
	} {
		if err := os.Mkdir(filepath.Join(d.Path, "logs", tc.blocked), 0o700); err != nil {
			t.Fatal(err)
		}
		_, _, err := d.Logs(tc.nr)
		wantM2003(t, tc.blocked+" is a directory", err)
	}
}

func TestWriteJSON_Errors(t *testing.T) {
	d, _ := newDir(t)

	if err := d.WriteJSON("run.json", func() {}); err == nil {
		t.Error("unmarshalable value: want an error")
	}

	// The target is a non-empty directory: the rename fails and the temp file is removed.
	target := filepath.Join(d.Path, "state.json")
	if err := os.MkdirAll(filepath.Join(target, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	wantM2003(t, "rename over a directory", d.WriteJSON("state.json", map[string]int{"a": 1}))
	tmps, _ := filepath.Glob(filepath.Join(d.Path, "state.json.*.tmp"))
	if len(tmps) != 0 {
		t.Errorf("temp files left: %v", tmps)
	}

	// A read-only run directory: the temp file cannot be created.
	readOnly(t, d.Path)
	wantM2003(t, "create the temp file", d.WriteJSON("other.json", 1))
}

func TestOpenFile_Errors(t *testing.T) {
	wantM2003(t, "open a missing dir's file", func() error {
		_, err := openFile(filepath.Join(t.TempDir(), "missing", "f"), os.O_WRONLY|os.O_CREATE)
		return err
	}())
}
