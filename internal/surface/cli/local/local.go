// Package local is the --local composition root: it reads a pipeline file,
// wires the built-in parts into the engine and runs it in-process. It exists
// so surface/cli never imports the engine, the part host or the parts
// (layers.md; the "until M2" archtest exceptions). M2 replaces it with the
// assemble package and a daemon client.
package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/engine"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/parts/builtin/agent"
	"github.com/TristanBietsch/mill/internal/parts/builtin/sh"
	"github.com/TristanBietsch/mill/internal/parts/builtin/stdout"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

// Options is everything Run needs.
type Options struct {
	File      string            // pipeline file path
	Inputs    map[string]any    // --input values, already decoded
	Stdin     []json.RawMessage // items for the first source node
	StoreRoot string            // run store root (the data dir)
	Out       io.Writer         // results stream: the stdout part writes here
	Progress  io.Writer         // human progress lines
}

// Result is the outcome of a run that got as far as creating a run directory.
// RunID and Dir are empty when the run failed before that (parse, compile or
// input errors).
type Result struct {
	RunID    string
	Pipeline string
	State    string // done, failed or cancelled
	Outputs  map[string]any
	Dir      string
}

// Run parses, compiles and executes the pipeline in o.File. The error is nil
// exactly when the run is done; for a cancelled run it is the context error.
func Run(ctx context.Context, o Options) (Result, error) {
	src, err := os.ReadFile(o.File)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Result{}, &errs.Error{
				Code: "M1201", Message: "pipeline file not found", File: o.File,
				Help: "mill run <pipeline.mill.yaml>",
			}
		}
		return Result{}, &errs.Error{Code: "M1201", Message: "cannot read pipeline file: " + err.Error(), File: o.File}
	}
	spec, err := pipeline.Parse(o.File, src)
	if err != nil {
		return Result{}, err
	}
	env, err := expr.NewEnv()
	if err != nil {
		return Result{}, err
	}

	clk := clock.Real{}
	reg := parthost.New()
	reg.Register("sh", sh.New(clk))
	reg.Register("agent", agent.New(clk))
	reg.Register("stdout", stdout.New())

	g, err := pipeline.Compile(spec, env, reg)
	if err != nil {
		return Result{}, err
	}
	if err := checkInputs(g.Inputs, o.Inputs); err != nil {
		return Result{}, err
	}

	res := engine.Run(ctx, g, engine.Options{
		Parts: reg, Clock: clk, StoreRoot: o.StoreRoot, Inputs: o.Inputs,
		Stdin: o.Stdin, Out: o.Out, Progress: o.Progress,
	})
	return Result{
		RunID: string(res.RunID), Pipeline: g.Name, State: string(res.State),
		Outputs: res.Outputs, Dir: res.Dir,
	}, res.Err
}

// checkInputs rejects --input names the pipeline does not declare (M1303).
func checkInputs(declared []pipeline.InputDecl, given map[string]any) error {
	names := make([]string, len(declared))
	known := make(map[string]bool, len(declared))
	for i, d := range declared {
		names[i] = d.Name
		known[d.Name] = true
	}
	for _, name := range sortedKeys(given) {
		if known[name] {
			continue
		}
		return &errs.Error{
			Code: "M1303", Message: fmt.Sprintf("unknown input %q", name),
			Help: inputHelp(name, names),
		}
	}
	return nil
}

func inputHelp(name string, declared []string) string {
	best, bestD := "", 3
	for _, d := range declared {
		if dist := levenshtein(name, d); dist < bestD {
			best, bestD = d, dist
		}
	}
	switch {
	case best != "":
		return "did you mean " + best
	case len(declared) == 0:
		return "this pipeline declares no inputs"
	default:
		return "declared inputs: " + strings.Join(declared, ", ")
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// levenshtein is the edit distance between a and b (by rune).
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}
