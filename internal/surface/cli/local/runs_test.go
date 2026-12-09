package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/errs"
)

// fakeRun makes root/runs/<id>/ with a frozen diagram and an event log.
func fakeRun(t *testing.T, root, id, events string) string {
	t.Helper()
	dir := filepath.Join(root, "runs", id)
	if err := os.MkdirAll(filepath.Join(dir, "pipeline"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pipeline", "p.mmd"), []byte("%% mill: 1\nflowchart TD\n    a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(events), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const created = `{"seq":1,"ts":"2026-12-07T10:00:00Z","type":"RunCreated","data":{"log_v":1,"run":"abcd1","pipeline":"p","bundle_hash":"","local":true}}` + "\n"

func TestFindRun(t *testing.T) {
	root := t.TempDir()
	fakeRun(t, root, "abcd1", created+`{"seq":2,"ty`) // a torn last line
	fakeRun(t, root, "abcd12", created)
	fakeRun(t, root, "beef1", created)

	if _, ok, err := FindRun(filepath.Join(root, "none"), "abcd1"); ok || err != nil {
		t.Errorf("no store: ok %v err %v", ok, err)
	}
	for _, arg := range []string{"abc", "ab/cd", "dead"} { // too short, a path, no match
		if _, ok, err := FindRun(root, arg); ok || err != nil {
			t.Errorf("%q: ok %v err %v", arg, ok, err)
		}
	}
	// An exact id wins over a longer one it prefixes.
	r, ok, err := FindRun(root, "abcd1")
	if !ok || err != nil || r.ID != "abcd1" || len(r.Events) != 1 || !strings.HasSuffix(r.Diagram, "p.mmd") {
		t.Errorf("abcd1: %+v ok %v err %v", r, ok, err)
	}
	if r, ok, err := FindRun(root, "beef"); !ok || err != nil || r.ID != "beef1" {
		t.Errorf("prefix: %+v ok %v err %v", r, ok, err)
	}
	if _, _, err := FindRun(root, "abcd"); !isCode(err, "M1312") {
		t.Errorf("two matches: %v", err)
	}
}

func TestFindRun_Unreadable(t *testing.T) {
	root := t.TempDir()
	dir := fakeRun(t, root, "abcd1", created)
	if err := os.Remove(filepath.Join(dir, "events.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "events.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := FindRun(root, "abcd1"); !ok || !isCode(err, "M2003") {
		t.Errorf("log is a dir: ok %v err %v", ok, err)
	}
	if err := os.Remove(filepath.Join(dir, "pipeline", "p.mmd")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "pipeline", "p.mmd"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := FindRun(root, "abcd1"); !ok || !isCode(err, "M2003") {
		t.Errorf("diagram is a dir: ok %v err %v", ok, err)
	}
}

func isCode(err error, code string) bool {
	e, ok := errs.As(err)
	return ok && e.Code == code
}
