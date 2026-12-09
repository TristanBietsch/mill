// Package store persists runs as plain files: an append-only event log,
// output items, raw logs and small JSON snapshots (storage.md §1, §3).
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
)

const (
	dirMode  os.FileMode = 0o700
	fileMode os.FileMode = 0o600
)

// RunDir is one run's directory: root/runs/<id>/. Event is safe for
// concurrent use; the other methods write distinct files and need no lock.
type RunDir struct {
	Path string

	clk clock.Clock

	mu     sync.Mutex // guards seq, events, closed
	seq    uint64
	events *os.File
	closed bool
}

// Create makes root/runs/<id>/ with items/ and logs/ (all 0700) and opens
// events.jsonl (0600). It fails if the run directory already exists. Event
// timestamps come from clk.
func Create(root string, id core.RunID, clk clock.Clock) (*RunDir, error) {
	if err := checkName("run id", string(id)); err != nil {
		return nil, err
	}
	runs := filepath.Join(root, "runs")
	if err := mkdirAll(runs); err != nil {
		return nil, err
	}
	path := filepath.Join(runs, string(id))
	if err := os.Mkdir(path, dirMode); err != nil {
		return nil, osErr(err, "create the run directory", path)
	}
	if err := os.Chmod(path, dirMode); err != nil {
		return nil, osErr(err, "set the run directory's mode", path)
	}
	for _, sub := range []string{"items", "logs"} {
		if err := mkdirAll(filepath.Join(path, sub)); err != nil {
			return nil, err
		}
	}
	f, err := openFile(filepath.Join(path, "events.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND)
	if err != nil {
		return nil, err
	}
	return &RunDir{Path: path, clk: clk, events: f}, nil
}

// Append stamps p with the next seq (from 1) and the clock's time, writes
// it as one line of events.jsonl and returns the event as written, for the
// caller to fold. RunCreated and RunFinished are fsynced; other events are
// not yet (group commit is M1 slice D).
func (d *RunDir) Append(nr string, p event.Payload) (event.Event, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return event.Event{}, errors.New("store: event on closed run dir")
	}
	e := event.Event{Seq: d.seq + 1, TS: d.clk.Now().UTC(), NR: nr, Payload: p}
	line, err := event.Encode(e)
	if err != nil {
		return event.Event{}, fmt.Errorf("store: %w", err)
	}
	if _, err := d.events.Write(append(line, '\n')); err != nil {
		return event.Event{}, osErr(err, "append to the event log", d.events.Name())
	}
	d.seq++
	if t := e.Type(); t == event.TypeRunCreated || t == event.TypeRunFinished {
		if err := d.events.Sync(); err != nil {
			return event.Event{}, osErr(err, "sync the event log", d.events.Name())
		}
	}
	return e, nil
}

// WriteItems writes items to items/<nr>/<port>.jsonl, one per line, replacing
// any previous file. FileRef.Path (a local view filled at delivery) is never stored.
func (d *RunDir) WriteItems(nr, port string, items []core.Item) error {
	if err := checkName("node run", nr); err != nil {
		return err
	}
	if err := checkName("port", port); err != nil {
		return err
	}
	dir := filepath.Join(d.Path, "items", nr)
	if err := mkdirAll(dir); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf) // Encode appends the newline
	enc.SetEscapeHTML(false)
	for _, it := range items {
		if len(it.Files) > 0 {
			files := make([]core.FileRef, len(it.Files))
			copy(files, it.Files)
			for i := range files {
				files[i].Path = ""
			}
			it.Files = files
		}
		if err := enc.Encode(it); err != nil {
			return fmt.Errorf("store: marshal item: %w", err)
		}
	}
	f, err := openFile(filepath.Join(dir, port+".jsonl"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		_ = f.Close()
		return osErr(err, "write items", f.Name())
	}
	if err := f.Close(); err != nil {
		return osErr(err, "write items", f.Name())
	}
	return nil
}

// Logs opens logs/<nr>.out.log and logs/<nr>.err.log for writing. The caller closes both.
func (d *RunDir) Logs(nr string) (stdout, stderr io.WriteCloser, err error) {
	if err := checkName("node run", nr); err != nil {
		return nil, nil, err
	}
	const flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	o, err := openFile(filepath.Join(d.Path, "logs", nr+".out.log"), flags)
	if err != nil {
		return nil, nil, err
	}
	e, err := openFile(filepath.Join(d.Path, "logs", nr+".err.log"), flags)
	if err != nil {
		_ = o.Close()
		return nil, nil, err
	}
	return o, e, nil
}

// WriteJSON atomically replaces <run dir>/<name> with v as JSON plus a
// newline: temp file in the same dir, fsync, rename. No temp file remains on
// success or failure, and on failure the previous file is untouched.
func (d *RunDir) WriteJSON(name string, v any) (err error) {
	if err := checkName("file name", name); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("store: marshal %s: %w", name, err)
	}
	return writeAtomic(d.Path, name, append(b, '\n'))
}

// Freeze writes files, base name → content, into <run dir>/pipeline/: the
// frozen copy of the pipeline the run used (storage.md §1).
func (d *RunDir) Freeze(files map[string][]byte) error {
	dir := filepath.Join(d.Path, "pipeline")
	if err := mkdirAll(dir); err != nil {
		return err
	}
	for name, b := range files {
		if err := checkName("file name", name); err != nil {
			return err
		}
		if err := writeAtomic(dir, name, b); err != nil {
			return err
		}
	}
	return nil
}

// writeAtomic replaces dir/name with b: temp file, fsync, rename.
func writeAtomic(dir, name string, b []byte) (err error) {
	path := filepath.Join(dir, name)
	tmp, err := os.CreateTemp(dir, name+".*.tmp") // created 0600
	if err != nil {
		return osErr(err, "write "+name, path)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(fileMode); err != nil {
		return osErr(err, "write "+name, path)
	}
	if _, err = tmp.Write(b); err != nil {
		return osErr(err, "write "+name, path)
	}
	if err = tmp.Sync(); err != nil {
		return osErr(err, "sync "+name, path)
	}
	if err = tmp.Close(); err != nil {
		return osErr(err, "write "+name, path)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return osErr(err, "write "+name, path)
	}
	return nil
}

// Close flushes and closes the event log. Later Event calls fail; Close is idempotent.
func (d *RunDir) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	serr := d.events.Sync()
	cerr := d.events.Close()
	if serr != nil {
		return osErr(serr, "sync the event log", d.events.Name())
	}
	if cerr != nil {
		return osErr(cerr, "close the event log", d.events.Name())
	}
	return nil
}

// mkdirAll creates dir and parents as 0700 whatever the umask: it chmods
// every directory it had to create.
func mkdirAll(dir string) error {
	var missing []string
	for p := dir; ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return osErr(err, "read a directory", p)
		}
		missing = append(missing, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], dirMode); err != nil && !errors.Is(err, os.ErrExist) {
			return osErr(err, "create a directory", missing[i])
		}
		if err := os.Chmod(missing[i], dirMode); err != nil {
			return osErr(err, "set a directory's mode", missing[i])
		}
	}
	return nil
}

// openFile opens path with flags and forces mode 0600 whatever the umask.
func openFile(path string, flags int) (*os.File, error) {
	f, err := os.OpenFile(path, flags, fileMode)
	if err != nil {
		return nil, osErr(err, "open a file", path)
	}
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		return nil, osErr(err, "set a file's mode", path)
	}
	return f, nil
}

// osErr is an OS failure on path (no permission, disk full): M2003 with the
// path, so it never renders as M0001 "a bug in mill".
func osErr(err error, op, path string) error {
	return errs.Wrap(err, "M2003", "cannot %s in the run store", op).At(path, 0, 0)
}

// checkName rejects values that are empty or would escape the run directory.
func checkName(what, s string) error {
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\`) || strings.ContainsRune(s, 0) {
		return fmt.Errorf("store: invalid %s %q", what, s)
	}
	return nil
}
