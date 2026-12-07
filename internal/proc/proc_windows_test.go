//go:build windows

package proc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/clock"
	"github.com/TristanBietsch/mill/internal/proc"
)

func TestStartUnsupported(t *testing.T) {
	cmd := proc.Command("cmd", "/c", "exit 0")
	err := proc.Start(context.Background(), cmd, clock.Real{})
	if err == nil || !strings.Contains(err.Error(), "not supported on windows") {
		t.Fatalf("Start error = %v, want not supported on windows", err)
	}
	if cmd.Process != nil {
		t.Error("Start started a process")
	}
}
