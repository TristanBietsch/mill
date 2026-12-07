//go:build unix

package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
)

func TestPerms(t *testing.T) {
	// A hostile umask strips the owner write bit; Create must chmod explicitly.
	root := t.TempDir()
	old := syscall.Umask(0o277)
	defer syscall.Umask(old)
	d, err := Create(root, core.RunID("0b9e4c1a7d2f4e6b9a1c3d5e7f901234"), clock.NewFake(t0))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.Append("", event.RunCreated{LogV: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteItems("a@1", "out", []core.Item{{Data: json.RawMessage(`1`)}}); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteJSON("run.json", map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	o, e, err := d.Logs("a@1")
	if err != nil {
		t.Fatal(err)
	}
	_ = o.Close()
	_ = e.Close()

	wantMode := map[string]os.FileMode{
		"":                    0o700,
		"events.jsonl":        0o600,
		"items":               0o700,
		"items/a@1":           0o700,
		"items/a@1/out.jsonl": 0o600,
		"logs":                0o700,
		"logs/a@1.out.log":    0o600,
		"logs/a@1.err.log":    0o600,
		"run.json":            0o600,
	}
	for rel, want := range wantMode {
		fi, err := os.Stat(filepath.Join(d.Path, rel))
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%q mode = %o, want %o", rel, got, want)
		}
	}
	for _, p := range []string{filepath.Dir(d.Path)} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o700 {
			t.Errorf("%q mode = %o, want 700", p, fi.Mode().Perm())
		}
	}
}

// An OS failure in the store (a read-only --store dir, a full disk) is a
// coded M2003 naming the path, never M0001 "a bug in mill".
func TestOSErrorsAreM2003(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o500); err != nil { //nolint:gosec // a read-only directory for the test
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) }) //nolint:gosec // restore so TempDir can clean up
	_, err := Create(ro, core.RunID("0b9e4c1a7d2f4e6b9a1c3d5e7f901234"), clock.NewFake(t0))
	e, ok := errs.As(err)
	if !ok || e.Code != "M2003" || e.Where.File != filepath.Join(ro, "runs") {
		t.Fatalf("Create on a read-only root: err = %v, want M2003 at %s", err, filepath.Join(ro, "runs"))
	}

	d, _ := newDir(t)
	logs := filepath.Join(d.Path, "logs")
	if err := os.Chmod(logs, 0o500); err != nil { //nolint:gosec // a read-only directory for the test
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(logs, 0o700) }) //nolint:gosec // restore so TempDir can clean up
	_, _, err = d.Logs("a@1")
	if e, ok := errs.As(err); !ok || e.Code != "M2003" || e.Where.File == "" {
		t.Fatalf("Logs in a read-only dir: err = %v, want M2003 with the path", err)
	}
}
