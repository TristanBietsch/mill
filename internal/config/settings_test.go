package config_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/config"
	"github.com/TristanBietsch/mill/internal/errs"
)

func TestSettings_Defaults(t *testing.T) {
	v, warn, err := config.Resolve(nil)
	if err != nil || len(warn) != 0 {
		t.Fatalf("warn = %q err = %v", warn, err)
	}
	if v.MaxNodes != 16 || v.MaxAgents != 4 { // spec §19.6
		t.Fatalf("values = %+v, want 16 and 4", v)
	}
	reg := config.Registry()
	if len(reg) != 2 || reg[0].ID != "max_concurrent_nodes" || reg[1].ID != "max_concurrent_agents" {
		t.Fatalf("registry = %+v", reg)
	}
	for _, s := range reg {
		if s.Default < s.Min || s.Default > s.Max || s.Help == "" || !strings.HasPrefix(s.Env, "MILL_") {
			t.Errorf("setting %+v", s)
		}
	}
}

func TestSettings_EnvOverrides(t *testing.T) {
	v, _, err := config.Resolve([]string{"MILL_MAX_CONCURRENT_NODES=1", "MILL_MAX_CONCURRENT_AGENTS=64", "PATH=/bin"})
	if err != nil || v.MaxNodes != 1 || v.MaxAgents != 64 {
		t.Fatalf("values = %+v err = %v", v, err)
	}
}

func TestSettings_BadValue(t *testing.T) {
	for _, val := range []string{"abc", "0", "65", " 4", "+4", "-1", "4.0", "99999999999999999999"} {
		_, _, err := config.Resolve([]string{"MILL_MAX_CONCURRENT_AGENTS=" + val})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != "M8002" || e.Class != errs.ClassUser {
			t.Errorf("%q: err = %v, want M8002 class user", val, err)
			continue
		}
		if !strings.Contains(e.Message, "MILL_MAX_CONCURRENT_AGENTS") || !strings.Contains(e.Message, "1 to 64") {
			t.Errorf("%q: message = %q, want the variable and the range", val, e.Message)
		}
	}
}

func TestSettings_EmptyIsUnset(t *testing.T) {
	v, _, err := config.Resolve([]string{"MILL_MAX_CONCURRENT_NODES=", "MILL_MAX_CONCURRENT_AGENTS="})
	if err != nil || v.MaxNodes != 16 || v.MaxAgents != 4 {
		t.Fatalf("values = %+v err = %v", v, err)
	}
}

func TestSettings_NearMissWarns(t *testing.T) {
	_, warn, err := config.Resolve([]string{"MILL_MAX_CONCURENT_AGENTS=2", "MILL_RUN_ID=r", "MILL_NODE_ID=n", "MILL_UNRELATED=x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "MILL_MAX_CONCURENT_AGENTS") || !strings.Contains(warn[0], "MILL_MAX_CONCURRENT_AGENTS") {
		t.Fatalf("warnings = %q, want one naming the typo and the right name", warn)
	}
	if strings.Contains(warn[0], "\n") {
		t.Errorf("warning is not one line: %q", warn[0])
	}
}
