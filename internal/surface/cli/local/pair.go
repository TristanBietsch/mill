package local

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/expr"
	"github.com/TristanBietsch/mill/internal/luaapi"
	"github.com/TristanBietsch/mill/internal/mermaid"
	"github.com/TristanBietsch/mill/internal/parthost"
	"github.com/TristanBietsch/mill/internal/paths"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

// Pair is a pipeline as read (spec §7): the diagram and its spec file.
// Spec is empty for a diagram read alone (a piped `validate` without
// --spec), which gets only the checks that need no spec.
type Pair struct {
	Diagram, Spec       string // paths, as given
	DiagramSrc, SpecSrc []byte
}

// SpecPath is the spec file next to a diagram: x.mmd → x.lua.
func SpecPath(diagram string) string {
	return strings.TrimSuffix(diagram, ".mmd") + ".lua"
}

// Resolve turns a command's pipeline argument into a .mmd path: a path (it
// ends in .mmd or holds a separator) as given, else a pipeline name looked
// up in .mill/pipelines, then in the user's pipelines directory (spec §7.1).
// A name found nowhere resolves to its project path, so the not-found error
// names it.
func Resolve(arg string) string {
	if strings.HasSuffix(arg, ".mmd") || strings.ContainsRune(arg, '/') || strings.ContainsRune(arg, filepath.Separator) {
		return arg
	}
	project := filepath.Join(".mill", "pipelines", arg+".mmd")
	if _, err := os.Stat(project); err == nil {
		return project
	}
	if dir, err := paths.ConfigDir(); err == nil {
		if user := filepath.Join(dir, "pipelines", arg+".mmd"); fileExists(user) {
			return user
		}
	}
	return project
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ReadDiagram reads a diagram file (M1201 when it is missing).
func ReadDiagram(file string) ([]byte, error) {
	src, err := readFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errs.New("M1201", "pipeline file not found").At(file, 0, 0).
			WithHelp("mill run <pipeline.mmd>")
	}
	return src, err
}

// ReadPair reads the diagram file and its spec file: spec, or the .lua next
// to the diagram when spec is "" (M1201 when the diagram or a named spec is
// missing, M2130 when the one next to it is).
func ReadPair(file, spec string) (Pair, error) {
	p := Pair{Diagram: file}
	var err error
	if p.DiagramSrc, err = ReadDiagram(file); err != nil {
		return p, err
	}
	if spec != "" {
		return ReadPairSpec(p, spec)
	}
	p.Spec = SpecPath(file)
	if p.SpecSrc, err = readFile(p.Spec); errors.Is(err, fs.ErrNotExist) {
		return p, errs.New("M2130", "the diagram has no spec file next to it").At(file, 0, 0).
			WithHelp("write " + p.Spec + ", or start a pair with mill new <name>")
	}
	return p, err
}

// ReadPairSpec reads the spec file a command named (--spec) into p.
func ReadPairSpec(p Pair, spec string) (Pair, error) {
	var err error
	p.Spec = spec
	if p.SpecSrc, err = readFile(spec); errors.Is(err, fs.ErrNotExist) {
		return p, errs.New("M1201", "spec file not found").At(spec, 0, 0).
			WithHelp("--spec names the diagram's .lua file")
	}
	return p, err
}

func readFile(file string) ([]byte, error) {
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errs.Wrap(err, "M2003", "cannot read pipeline file").At(file, 0, 0)
	}
	return b, err
}

// Check parses and compiles p against the parts a run has. g is nil when
// p has no spec or err is set. A subgraph (M3065) is a warning here, since
// only `run` refuses it, followed by the unconnected-port warnings (M3030).
func Check(p Pair) (g *pipeline.Graph, warnings []*errs.Error, err error) {
	d, err := mermaid.Parse(p.Diagram, p.DiagramSrc)
	if err != nil {
		return nil, nil, err
	}
	if p.Spec == "" {
		err = pipeline.CheckDiagram(p.Diagram, p.DiagramSrc, d)
	} else {
		g, err = compileMermaid(context.Background(), p, d, registry(clock.Real{}))
	}
	if pipeline.IsSubgraph(err) {
		e, _ := errs.As(err)
		warnings, err = append(warnings, e), nil
	}
	if err != nil {
		return nil, nil, err
	}
	if g != nil {
		warnings = append(warnings, pipeline.Unconnected(g)...)
	}
	return g, warnings, nil
}

// compile reads, parses and compiles the pipeline in file against reg, as
// a run does: a subgraph (M3065) is an error.
func compile(ctx context.Context, file string, reg *parthost.Registry) (*pipeline.Graph, Pair, error) {
	p, err := ReadPair(file, "")
	if err != nil {
		return nil, p, err
	}
	d, err := mermaid.Parse(p.Diagram, p.DiagramSrc)
	if err != nil {
		return nil, p, err
	}
	g, err := compileMermaid(ctx, p, d, reg)
	return g, p, err
}

func compileMermaid(ctx context.Context, p Pair, d *mermaid.File, reg *parthost.Registry) (*pipeline.Graph, error) {
	sf, err := luaapi.Load(ctx, p.Spec, p.SpecSrc)
	if err != nil {
		return nil, err
	}
	env, err := expr.NewEnv()
	if err != nil {
		return nil, err
	}
	return pipeline.CompileMermaid(pipeline.Mermaid{
		DiagramPath: p.Diagram, DiagramSrc: p.DiagramSrc, Diagram: d, Spec: sf, SpecSrc: p.SpecSrc,
	}, env, reg)
}
