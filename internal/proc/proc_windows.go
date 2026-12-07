//go:build windows

package proc

import (
	"context"
	"errors"
	"os/exec"

	"github.com/TristanBietsch/mill/internal/clock"
)

// Start is not supported on Windows (tier 2, ADR-030): callers wrap the error
// as the start failure of their part.
func Start(_ context.Context, _ *exec.Cmd, _ clock.Clock) error {
	return errors.New("proc: running commands is not supported on windows (tier 2, ADR-030)")
}
