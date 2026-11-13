package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/paths"
	"github.com/TristanBietsch/mill/internal/surface/cli/local"
)

const (
	exitFailed = 1 // run failed or was cancelled (§17.2)

	runUsage = "mill run <pipeline.mill.yaml> [--input k=v]... [--stdin] [--text] [--json] [--store dir]"
)

// runFlagNames backs the did-you-mean for an unknown flag.
var runFlagNames = []string{"--input", "--stdin", "--text", "--json", "--store"}

// runFlags is the parsed `mill run` command line.
type runFlags struct {
	file   string
	inputs map[string]any
	stdin  bool
	text   bool
	json   bool
	store  string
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
		default:
			return f, errs.New("M1301", "unknown flag %q", name).Suggest(errs.Nearest(name, runFlagNames)...).WithHelp(runUsage)
		}
	}
	if f.file == "" {
		return f, errs.New("M1308", "no pipeline file given").WithHelp(runUsage)
	}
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
func runCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	f, err := parseRun(args)
	if err != nil {
		return fail(stderr, err)
	}
	var items []json.RawMessage
	if f.stdin {
		if items, err = readStdin(stdin, f.text); err != nil {
			return fail(stderr, err)
		}
	}
	root := f.store
	if root == "" {
		if root, err = paths.DataDir(); err != nil {
			return fail(stderr, err)
		}
	}
	if root, err = filepath.Abs(root); err != nil {
		return fail(stderr, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	res, err := local.Run(ctx, local.Options{
		File: f.file, Inputs: f.inputs, Stdin: items, StoreRoot: root,
		Out: stdout, Progress: stderr,
	})

	if res.RunID == "" { // no run directory: the error decides the exit code
		return fail(stderr, err)
	}
	if res.State == "done" || f.json {
		// --json always ends with the run record once a run dir exists,
		// so scripts get the run id and state on failure too (spec §14.1).
		printResult(stdout, stderr, res, f.json)
	}
	switch res.State {
	case "done":
		return exitOK
	case "cancelled":
		fmt.Fprintf(stderr, "cancelled · %s\n", res.Dir)
	default:
		if err != nil {
			fmt.Fprintln(stderr, errs.Human(err))
		}
		fmt.Fprintf(stderr, "run dir: %s\n", res.Dir)
	}
	return exitFailed
}

// fail prints err to stderr and returns its exit code.
func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, errs.Human(err))
	return errs.ExitCode(err)
}

// runRecord is the --json final line.
type runRecord struct {
	Run      string         `json:"run"`
	Pipeline string         `json:"pipeline"`
	State    string         `json:"state"`
	Outputs  map[string]any `json:"outputs"`
	Dir      string         `json:"dir"`
}

// printResult writes the final stdout line: the run record with --json
// (for any run that has a run dir), else, for a done run, the outputs
// object when the pipeline declares outputs.
func printResult(w, stderr io.Writer, res local.Result, asJSON bool) {
	var v any
	switch {
	case asJSON:
		outs := res.Outputs
		if outs == nil {
			outs = map[string]any{}
		}
		v = runRecord{Run: res.RunID, Pipeline: res.Pipeline, State: res.State, Outputs: outs, Dir: res.Dir}
	case len(res.Outputs) > 0:
		v = res.Outputs
	default:
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "error: encode result: %v\n", err)
		return
	}
	_, _ = w.Write(buf.Bytes())
}
