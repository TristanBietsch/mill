package local

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
)

// PastRun is a run read back from the store: the diagram it ran, frozen in
// its run dir, and its events so far.
type PastRun struct {
	ID         string
	Diagram    string // path of the frozen .mmd
	DiagramSrc []byte
	Events     []event.Event
}

// minPrefix is the shortest run id prefix FindRun matches.
const minPrefix = 4

// FindRun reads the run in root whose id is arg, or starts with it (at
// least 4 characters, one match). ok is false when no run matches, so the
// caller can say what it looked for; err is set when a run matches but
// cannot be read, or has no frozen pipeline (M1201).
func FindRun(root, arg string) (r PastRun, ok bool, err error) {
	if len(arg) < minPrefix || strings.ContainsAny(arg, `/\.`) {
		return r, false, nil
	}
	ents, err := os.ReadDir(filepath.Join(root, "runs"))
	if err != nil {
		return r, false, nil //nolint:nilerr // no store yet: no run matches
	}
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), arg) {
			continue
		}
		if r.ID != "" {
			return r, false, errs.New("M1312", "run id %q matches more than one run", arg).
				WithHelp("give more of the id")
		}
		r.ID = e.Name()
		if e.Name() == arg {
			break
		}
	}
	if r.ID == "" {
		return r, false, nil
	}
	dir := filepath.Join(root, "runs", r.ID)
	mmds, _ := filepath.Glob(filepath.Join(dir, "pipeline", "*.mmd"))
	if len(mmds) != 1 {
		return r, true, errs.New("M1201", "run %s has no copy of its pipeline", r.ID).At(dir, 0, 0).
			WithHelp("runs made before mill kept one cannot be drawn; render the pipeline by name")
	}
	r.Diagram = mmds[0]
	if r.DiagramSrc, err = readFile(r.Diagram); err != nil {
		return r, true, err
	}
	log, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r, true, errs.Wrap(err, "M2003", "cannot read the run's event log").At(dir, 0, 0)
	}
	for line := range bytes.Lines(log) {
		e, err := event.Decode(bytes.TrimSpace(line))
		if err != nil {
			// A torn last line (a crash mid-write) ends the log.
			break
		}
		r.Events = append(r.Events, e)
	}
	return r, true, nil
}
