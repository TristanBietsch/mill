// Package core is the CLI output kit: the one place that writes to the
// process streams and turns an error into text, JSON and an exit code
// (errors.md translation point T8).
package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/TristanBietsch/mill/internal/errs"
)

// IO is a command's streams. Results go to Out; errors, progress and
// warnings go to Err (spec §14.1). JSON is the --json flag.
type IO struct {
	In   io.Reader
	Out  io.Writer
	Err  io.Writer
	JSON bool
}

// Fail reports err and returns its exit code. Human output goes to Err; with
// JSON the §29.3 object goes to Out as one line, so scripts parse one
// stream. An err without a code is reported as M0001.
func (o IO) Fail(err error) int {
	if o.JSON {
		_, _ = o.Out.Write(append(errs.JSON(err), '\n'))
	} else {
		o.Explain(err)
	}
	return errs.ExitCode(err)
}

// Explain writes err's human form to Err without deciding an exit code. A
// failed run uses it: its exit code comes from the run state.
func (o IO) Explain(err error) {
	_, _ = io.WriteString(o.Err, errs.Human(err)+"\n")
}

// Warn writes err's warning form to Err. It never decides an exit code.
func (o IO) Warn(err error) {
	_, _ = io.WriteString(o.Err, errs.Warning(err)+"\n")
}

// Line writes v to Out as one line of JSON, without HTML escaping.
func (o IO) Line(v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return errs.Internal(fmt.Errorf("encode output: %w", err))
	}
	_, err := o.Out.Write(buf.Bytes())
	return err
}

// Text writes a formatted result to Out.
func (o IO) Text(format string, args ...any) { _, _ = fmt.Fprintf(o.Out, format, args...) }

// Note writes formatted progress or a warning to Err.
func (o IO) Note(format string, args ...any) { _, _ = fmt.Fprintf(o.Err, format, args...) }
