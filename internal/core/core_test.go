package core_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/TristanBietsch/mill/internal/core"
)

func TestNewRunID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{32}$`)
	seen := make(map[core.RunID]bool, 1000)
	for range 1000 {
		id := core.NewRunID()
		if !re.MatchString(string(id)) {
			t.Fatalf("bad run id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate run id %q", id)
		}
		seen[id] = true
	}
}

func TestStateTerminal(t *testing.T) {
	cases := map[core.State]bool{
		core.StateDone:      true,
		core.StateFailed:    true,
		core.StateCancelled: true,
		core.StatePending:   false,
		core.StateWorking:   false,
		core.StateRetrying:  false,
	}
	for s, want := range cases {
		if got := s.Terminal(); got != want {
			t.Errorf("%s.Terminal() = %v, want %v", s, got, want)
		}
	}
}

func TestItemJSON(t *testing.T) {
	it := core.Item{
		Data: json.RawMessage(`{"a":1}`),
		Meta: core.ItemMeta{ID: "x@1/out/0", Node: "x", Port: "out"},
	}
	b, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, key := range []string{`"files"`, `"ws"`} {
		if strings.Contains(s, key) {
			t.Errorf("%s present in %s", key, s)
		}
	}
	if !strings.Contains(s, `"data":{"a":1}`) {
		t.Errorf("data missing in %s", s)
	}
}

func TestUsageJSON(t *testing.T) {
	var zero core.Usage
	if zero.TokensIn != 0 || zero.TokensOut != 0 || zero.TokensCache != 0 || zero.CostMicroUSD != 0 || zero.Model != "" {
		t.Fatalf("non-zero zero value: %+v", zero)
	}
	in := core.Usage{TokensIn: 1, TokensOut: 2, TokensCache: 3, CostMicroUSD: 4, Model: "m"}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out core.Usage
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("round trip: got %+v, want %+v", out, in)
	}
}
