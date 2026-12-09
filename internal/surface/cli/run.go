package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/TristanBietsch/mill/internal/core/budget"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/paths"
	"github.com/TristanBietsch/mill/internal/render"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

const (
	exitFailed = 1 // run failed or was cancelled (§17.2)
	exitBudget = 9 // run stopped by its budget (§17.2)

	runUsage = "mill run <pipeline.mmd> [--input k=v]... [--stdin] [--text] [--json] [--store dir] [--budget-tokens n] [--local] [--no-color]"
)

// runFlagNames backs the did-you-mean for an unknown flag.
var runFlagNames = []string{"--input", "--stdin", "--text", "--json", "--store", "--budget-tokens", "--local", "--no-color"}

// storeRoot is the run store: --store, else the data dir, made absolute.
func storeRoot(flag string) (string, error) {
	root := flag
	if root == "" {
		var err error
		if root, err = paths.DataDir(); err != nil {
			return "", errs.Wrap(err, "M2003", "cannot find the data directory").
				WithHelp("set MILL_DATA_DIR or pass --store <dir>")
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", errs.Wrap(err, "M2003", "cannot resolve the store directory %q", root)
	}
	return abs, nil
}

// runFlags is the parsed `mill run` command line.
type runFlags struct {
	file   string
	inputs map[string]any
	stdin  bool
	text   bool
	json   bool
	store  string
	// local is --local. It changes nothing in M1: every run is in-process
	// (F1); the flag keeps cron lines valid once the daemon is the default.
	local bool
	// noColor is --no-color: the live diagram draws without color.
	noColor bool
	// budgetTokens is --budget-tokens, 0 when not given.
	budgetTokens int64
}

// parseRun parses args (everything after "run"). Flags and the pipeline file
// may appear in any order.
func parseRun(args []string) (runFlags, error) {
	f := runFlags{inputs: map[string]any{}}
	// value returns the value of a flag that takes one: --flag=v or --flag v.
	value := func(i *int, name, inline string, hasInline bool) (string, error) {
		if hasInline {
			return inline, nil
		}
		if *i+1 >= len(args) {
			return "", errs.New("M1308", "%s needs a value", name).WithHelp(runUsage)
		}
		*i++
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			if f.file != "" {
				return f, errs.New("M1312", "unexpected argument %q", a).WithHelp(runUsage)
			}
			f.file = a
			continue
		}
		name, inline, hasInline := strings.Cut(a, "=")
		switch name {
		case "--stdin":
			f.stdin = true
		case "--text":
			f.text = true
		case "--json":
			f.json = true
		case "--local":
			f.local = true
		case "--no-color":
			f.noColor = true
		case "--input":
			v, err := value(&i, name, inline, hasInline)
			if err != nil {
				return f, err
			}
			k, raw, ok := strings.Cut(v, "=")
			if !ok || k == "" {
				return f, errs.New("M1302", "--input %q is not key=value", v).WithHelp("--input name=value")
			}
			f.inputs[k] = parseInputValue(raw)
		case "--store":
			v, err := value(&i, name, inline, hasInline)
			if err != nil {
				return f, err
			}
			f.store = v
		case "--budget-tokens":
			v, err := value(&i, name, inline, hasInline)
			if err != nil {
				return f, err
			}
			n, err := budget.ParseCount(v)
			if err != nil {
				return f, errs.New("M1305", "--budget-tokens %q is not a token count", v).WithHelp(err.Error())
			}
			f.budgetTokens = n
		default:
			return f, errs.New("M1301", "unknown flag %q", name).Suggest(errs.Nearest(name, runFlagNames)...).WithHelp(runUsage)
		}
	}
	switch f.file {
	case "":
		return f, errs.New("M1308", "no pipeline file given").WithHelp(runUsage)
	case "-": // spec §14.5: stdin carries items, never the pipeline
		return f, errs.New("M1312", "mill run reads the pipeline from a file; stdin is for items").
			WithHelp("mill run <pipeline.mmd> --stdin < items.jsonl")
	}
	f.file = local.Resolve(f.file)
	return f, nil
}

// parseInputValue decodes raw as JSON when it is one JSON value (n=2 gives
// 2, x={"a":1} gives an object), else keeps it as a string.
func parseInputValue(raw string) any {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return raw
	}
	if _, err := dec.Token(); err != io.EOF { // trailing data: not one value
		return raw
	}
	return v
}

// readStdin reads JSONL items; with text each line becomes a JSON string.
func readStdin(r io.Reader, text bool) ([]json.RawMessage, error) {
	var items []json.RawMessage
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSuffix(sc.Bytes(), []byte("\r"))
		if text {
			b, err := json.Marshal(string(line))
			if err != nil {
				return nil, err
			}
			items = append(items, b)
			continue
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if !json.Valid(line) {
			return nil, errs.New("M1311", "--stdin line %d is not valid JSON", n).
				WithHelp("one JSON value per line, or pass --text for plain lines")
		}
		items = append(items, json.RawMessage(bytes.Clone(line)))
	}
	if err := sc.Err(); err != nil {
		return nil, errs.Wrap(err, "M2003", "cannot read stdin")
	}
	return items, nil
}

// runCmd implements `mill run`. It returns the process exit code.
func runCmd(o core.IO, args []string) int {
	f, err := parseRun(args)
	if err != nil {
		return o.Fail(err)
	}
	var items []json.RawMessage
	if f.stdin {
		if items, err = readStdin(o.In, f.text); err != nil {
			return o.Fail(err)
		}
	}
	root, err := storeRoot(f.store)
	if err != nil {
		return o.Fail(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := local.Options{
		File: f.file, Inputs: f.inputs, Stdin: items, StoreRoot: root,
		Out: o.Out, Progress: o.Err, BudgetTokens: f.budgetTokens,
	}
	lv := startLive(o, f)
	if lv != nil {
		opts.Progress, opts.OnEvent = lv.progress, lv.event
		if stdoutTTY(o) { // items on the same terminal go above the diagram too
			opts.Out = lv.items
		}
	}
	stopResize := func() {}
	if lv != nil {
		stopResize = onResize(func() {
			if w, h, ok := stderrSize(o); ok {
				lv.resize(w, h-1)
			}
		})
	}
	res, err := local.Run(ctx, opts)
	stopResize()
	if lv != nil {
		lv.flush()
	}

	if res.RunID == "" { // no run directory: the error decides the exit code
		return o.Fail(err)
	}
	if res.State == "done" || f.json {
		// --json always ends with the run record once a run dir exists,
		// so scripts get the run id and state on failure too (spec §14.1).
		if pErr := printResult(o, res, err, f.json); pErr != nil {
			return o.Fail(pErr)
		}
	}
	switch res.State {
	case "done":
		return exitOK
	case "cancelled":
		if res.Reason == "budget" {
			o.Explain(err)
			o.Note("run dir: %s\n", res.Dir)
			return exitBudget
		}
		o.Note("cancelled · %s\n", res.Dir)
	default:
		if err != nil {
			o.Explain(err)
		}
		o.Note("run dir: %s\n", res.Dir)
	}
	// A run's exit code comes from its state, not its error's class (§17.2).
	return exitFailed
}

// runRecord is the --json final line. Error is the §29.3 object of the
// failure, absent for a done run.
type runRecord struct {
	Run      string         `json:"run"`
	Pipeline string         `json:"pipeline"`
	State    string         `json:"state"`
	Reason   string         `json:"reason,omitempty"`
	Outputs  map[string]any `json:"outputs"`
	Dir      string         `json:"dir"`
	Error    *errs.Object   `json:"error,omitempty"` // a failed or budget-stopped run
}

// printResult writes the final stdout line: the run record with --json
// (for any run that has a run dir), else, for a done run, the outputs
// object when the pipeline declares outputs.
func printResult(o core.IO, res local.Result, runErr error, asJSON bool) error {
	switch {
	case asJSON:
		outs := res.Outputs
		if outs == nil {
			outs = map[string]any{}
		}
		rec := runRecord{Run: res.RunID, Pipeline: res.Pipeline, State: res.State, Reason: res.Reason, Outputs: outs, Dir: res.Dir}
		if e, ok := errs.As(runErr); ok {
			rec.Error = errs.ToObject(e)
		}
		return o.Line(rec)
	case len(res.Outputs) > 0:
		return o.Line(res.Outputs)
	}
	return nil
}

// stdoutTTY reports whether stdout is a terminal; tests replace it.
var stdoutTTY = func(o core.IO) bool {
	_, ok := terminal(o.Out)
	return ok
}

// stderrSize is the size of stderr when it is a terminal; tests replace it.
var stderrSize = func(o core.IO) (w, h int, ok bool) {
	fd, ok := terminal(o.Err)
	if !ok {
		return 0, 0, false
	}
	w, h, err := termSize(fd)
	return w, h, err == nil && w > 0 && h > 1
}

// startLive returns the live diagram for a run when stderr is a terminal
// (spec §17.7): laid out once at the terminal's width, cut to its height.
// It is nil otherwise, or when the diagram does not parse (the run reports
// that itself).
func startLive(o core.IO, f runFlags) *live {
	w, h, ok := stderrSize(o)
	if !ok {
		return nil
	}
	src, err := local.ReadDiagram(f.file)
	if err != nil {
		return nil
	}
	d, err := mermaid.Parse(f.file, src)
	if err != nil {
		return nil
	}
	g := graphOf(d)
	lay, err := render.Layout(g, w)
	if err != nil {
		return nil
	}
	return newLive(o, g, lay, colorOn(o.Err, f.noColor), w, h-1)
}
