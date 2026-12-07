package local

import (
	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/pipeline"
)

// Lint parses and compiles file exactly as Run does, without settings or
// inputs, and returns the M3030 warnings. err is the first parse or compile
// error; warnings are nil when err is set.
func Lint(file string) (warnings []*errs.Error, err error) {
	g, err := compile(file, registry(clock.Real{}))
	if err != nil {
		return nil, err
	}
	return pipeline.Unconnected(g), nil
}
