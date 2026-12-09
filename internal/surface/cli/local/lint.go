package local

import (
	"github.com/TristanBietsch/mill/internal/errs"
)

// Lint reads the pipeline in file and its spec, and checks them exactly as
// Run compiles them, without settings or inputs. warnings are M3065 (a
// subgraph) and M3030; they are nil when err is set.
func Lint(file string) (warnings []*errs.Error, err error) {
	p, err := ReadPair(file, "")
	if err != nil {
		return nil, err
	}
	_, warnings, err = Check(p)
	return warnings, err
}
