package config_test

import (
	"testing"

	"github.com/TristanBietsch/mill/internal/config"
)

func TestDisplay(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("HOME", "/h")
	if got := config.Display("NO_COLOR"); got != "1" {
		t.Errorf("NO_COLOR = %q, want 1", got)
	}
	if got := config.Display("HOME"); got != "" {
		t.Errorf("HOME = %q, want empty: only display variables are read", got)
	}
}
