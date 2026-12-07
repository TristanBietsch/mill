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
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/config"
	"github.com/TristanBietsch/mill/internal/engine"
	"github.com/TristanBietsch/mill/internal/engine/sched"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/parts/builtin/agent"
	"github.com/TristanBietsch/mill/internal/parts/builtin/cmd"
	"github.com/TristanBietsch/mill/internal/parts/builtin/data"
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
	// BudgetTokens, when above zero, overrides the pipeline's budget.max_tokens.
	BudgetTokens int64
}

// Result is the outcome of a run that got as far as creating a run directory.
// RunID and Dir are empty when the run failed before that (parse, compile or
// input errors).
type Result struct {
	RunID    string
	Pipeline string
	State    string // done, failed or cancelled
	Reason   string // "cancelled" or "budget" for a cancelled run, else ""
	Outputs  map[string]any
	Dir      string
}

// Run parses, compiles and executes the pipeline in o.File. The error is nil
// exactly when the run is done; for a cancelled run it is the context error.
func Run(ctx context.Context, o Options) (Result, error) {
	// Settings first: a bad one stops the run before anything runs.
	settings, warnings, err := config.Load()
	if err != nil {
		return Result{}, err
	}
	for _, w := range warnings {
		if o.Progress != nil {
			_, _ = io.WriteString(o.Progress, w+"\n")
		}
	}

	clk := clock.Real{}
	reg := registry(clk)
	g, err := compile(o.File, reg)
	if err != nil {
		return Result{}, err
	}
	if err := checkInputs(g.Inputs, o.Inputs); err != nil {
		return Result{}, err
	}

	res := engine.Run(ctx, g, engine.Options{
		Parts: reg, Clock: clk, StoreRoot: o.StoreRoot, Inputs: o.Inputs,
		Stdin: o.Stdin, Out: o.Out, Progress: o.Progress, BudgetTokens: o.BudgetTokens,
		Sched: sched.New(map[string]int{engine.PoolNodes: settings.MaxNodes, engine.PoolAgents: settings.MaxAgents}),
	})
	return Result{
		RunID: string(res.RunID), Pipeline: g.Name, State: string(res.State), Reason: res.Reason,
		Outputs: res.Outputs, Dir: res.Dir,
	}, res.Err
}

// registry is the part registry every run and lint uses, so lint knows
// exactly the parts and ports a run would.
func registry(clk clock.Clock) *parthost.Registry {
	reg := parthost.New()
	reg.Register("sh", sh.New(clk))
	reg.Register("agent", agent.New(clk))
	reg.Register("stdout", stdout.New())
	reg.Register("exec", cmd.NewExec(clk))
	reg.Register("check", cmd.NewCheck(clk))
	reg.Register("map", data.NewMap())
	reg.Register("filter", data.NewFilter())
	reg.Register("if", data.NewIf())
	reg.Register("assert", data.NewAssert())
	reg.Register("fail", data.NewFail())
	reg.Register("noop", data.NewNoop())
	return reg
}

// compile reads, parses and compiles file against reg. Run and Lint both go
// through it, so they report the same error for the same file.
func compile(file string, reg *parthost.Registry) (*pipeline.Graph, error) {
	src, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.New("M1201", "pipeline file not found").At(file, 0, 0).
				WithHelp("mill run <pipeline.mill.yaml>")
		}
		return nil, errs.Wrap(err, "M2003", "cannot read pipeline file").At(file, 0, 0)
	}
	spec, err := pipeline.Parse(file, src)
	if err != nil {
		return nil, err
	}
	env, err := expr.NewEnv()
	if err != nil {
		return nil, err
	}
	return pipeline.Compile(spec, env, reg)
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
		e := errs.New("M1303", "unknown input %q", name)
		switch near := errs.Nearest(name, names); {
		case len(near) > 0:
			return e.Suggest(near...)
		case len(names) == 0:
			return e.WithHelp("this pipeline declares no inputs")
		default:
			return e.WithHelp("declared inputs: " + strings.Join(names, ", "))
		}
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
