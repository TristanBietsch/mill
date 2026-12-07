package budget

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
)

func TestNoLimits(t *testing.T) {
	l := New(Limits{})
	l = l.AddUsage(core.Usage{TokensIn: math.MaxInt32, TokensOut: math.MaxInt32})
	for range 1000 {
		var ok bool
		if l, ok = l.AddNodeRun(); !ok {
			t.Fatal("AddNodeRun refused with no limit")
		}
	}
	if h, ok := l.Exceeded(1000 * time.Hour); ok {
		t.Fatalf("Exceeded = %+v, want none", h)
	}
	if _, ok := l.WallLeft(time.Hour); ok {
		t.Fatal("WallLeft ok with no wall limit")
	}
}

func TestExceeded(t *testing.T) {
	tests := []struct {
		name   string
		limits Limits
		tokens int64
		wall   time.Duration
		want   Hit
		hit    bool
	}{
		{"tokens under", Limits{MaxTokens: 100}, 99, 0, Hit{}, false},
		{"tokens at limit", Limits{MaxTokens: 100}, 100, 0, Hit{}, false},
		{"tokens over", Limits{MaxTokens: 100}, 101, 0, Hit{LimitTokens, 101, 100}, true},
		{"wall under", Limits{MaxWall: time.Minute}, 0, time.Minute - time.Millisecond, Hit{}, false},
		{"wall at limit", Limits{MaxWall: time.Minute}, 0, time.Minute, Hit{}, false},
		{"wall over", Limits{MaxWall: time.Minute}, 0, time.Minute + 1500*time.Millisecond, Hit{LimitWall, 61500, 60000}, true},
		{"both set, none hit", Limits{MaxTokens: 10, MaxWall: time.Second}, 10, time.Second, Hit{}, false},
		{"both hit, tokens first", Limits{MaxTokens: 10, MaxWall: time.Second}, 11, 2 * time.Second, Hit{LimitTokens, 11, 10}, true},
		{"both set, only wall", Limits{MaxTokens: 10, MaxWall: time.Second}, 5, 2 * time.Second, Hit{LimitWall, 2000, 1000}, true},
		{"tokens unlimited", Limits{MaxWall: time.Second}, 1 << 40, 0, Hit{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := New(tt.limits).AddUsage(core.Usage{TokensIn: tt.tokens})
			got, ok := l.Exceeded(tt.wall)
			if ok != tt.hit || got != tt.want {
				t.Fatalf("Exceeded = %+v, %v; want %+v, %v", got, ok, tt.want, tt.hit)
			}
		})
	}
}

func TestExceededIgnoresNodes(t *testing.T) {
	l := New(Limits{MaxNodes: 1})
	l, _ = l.AddNodeRun()
	l, _ = l.AddNodeRun()
	if h, ok := l.Exceeded(0); ok {
		t.Fatalf("Exceeded = %+v, want none: nodes are enforced by AddNodeRun", h)
	}
}

func TestAddNodeRun(t *testing.T) {
	l := New(Limits{MaxNodes: 2})
	l, ok := l.AddNodeRun()
	if !ok || l.NodeRuns() != 1 {
		t.Fatalf("first: ok=%v runs=%d", ok, l.NodeRuns())
	}
	l, ok = l.AddNodeRun()
	if !ok || l.NodeRuns() != 2 {
		t.Fatalf("second (at limit): ok=%v runs=%d", ok, l.NodeRuns())
	}
	l2, ok := l.AddNodeRun()
	if ok {
		t.Fatal("third node-run accepted, want refusal")
	}
	if l2 != l {
		t.Fatalf("refusal changed the ledger: %+v -> %+v", l, l2)
	}
	if got, want := l2.NodesHit(), (Hit{LimitNodes, 3, 2}); got != want {
		t.Fatalf("NodesHit = %+v, want %+v", got, want)
	}
}

func TestPurity(t *testing.T) {
	base := New(Limits{MaxTokens: 10, MaxNodes: 5}).AddUsage(core.Usage{TokensIn: 3, TokensOut: 4})
	_ = base.AddUsage(core.Usage{TokensIn: 100})
	_, _ = base.AddNodeRun()
	_, _ = base.Exceeded(time.Hour)
	_ = base.NodesHit()
	_, _ = base.WallLeft(time.Hour)
	if base.Tokens() != 7 || base.NodeRuns() != 0 {
		t.Fatalf("receiver changed: tokens=%d runs=%d", base.Tokens(), base.NodeRuns())
	}
	if base.Limits() != (Limits{MaxTokens: 10, MaxNodes: 5}) {
		t.Fatalf("Limits = %+v", base.Limits())
	}
}

func TestAddUsageChainEqualsSum(t *testing.T) {
	us := []core.Usage{{TokensIn: 1, TokensOut: 2}, {TokensIn: 10}, {TokensOut: 20, TokensCache: 999}, {}}
	l := New(Limits{})
	var sum int64
	for _, u := range us {
		l = l.AddUsage(u)
		sum += u.TokensIn + u.TokensOut
	}
	if l.Tokens() != sum {
		t.Fatalf("Tokens = %d, want %d", l.Tokens(), sum)
	}
}

func TestAddUsage(t *testing.T) {
	tests := []struct {
		name  string
		start int64
		u     core.Usage
		want  int64
	}{
		{"in and out", 0, core.Usage{TokensIn: 3, TokensOut: 4}, 7},
		{"cache not counted", 0, core.Usage{TokensIn: 1, TokensCache: 50, CostMicroUSD: 9}, 1},
		{"negative in ignored", 5, core.Usage{TokensIn: -10, TokensOut: 2}, 7},
		{"negative out ignored", 5, core.Usage{TokensIn: 2, TokensOut: -10}, 7},
		{"both negative", 5, core.Usage{TokensIn: -1, TokensOut: -1}, 5},
		{"in+out overflow saturates", 0, core.Usage{TokensIn: math.MaxInt64, TokensOut: math.MaxInt64}, math.MaxInt64},
		{"total overflow saturates", math.MaxInt64 - 1, core.Usage{TokensIn: 5}, math.MaxInt64},
		{"already saturated", math.MaxInt64, core.Usage{TokensIn: 1}, math.MaxInt64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := New(Limits{}).AddUsage(core.Usage{TokensIn: tt.start})
			if got := l.AddUsage(tt.u).Tokens(); got != tt.want {
				t.Fatalf("Tokens = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestWallLeft(t *testing.T) {
	tests := []struct {
		name string
		max  time.Duration
		wall time.Duration
		want time.Duration
		ok   bool
	}{
		{"no limit", 0, time.Second, 0, false},
		{"fresh", time.Minute, 0, time.Minute, true},
		{"partway", time.Minute, 20 * time.Second, 40 * time.Second, true},
		{"at limit", time.Minute, time.Minute, 0, true},
		{"over never negative", time.Minute, time.Hour, 0, true},
		{"negative wall treated as zero", time.Minute, -time.Hour, time.Minute, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := New(Limits{MaxWall: tt.max}).WallLeft(tt.wall)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("WallLeft = %v, %v; want %v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestParseCount(t *testing.T) {
	valid := []struct {
		in   string
		want int64
	}{
		{"1", 1},
		{"1500", 1500},
		{"500k", 500000},
		{"500K", 500000},
		{"2m", 2000000},
		{"2M", 2000000},
		{"1_000_000", 1000000},
		{"1_0k", 10000},
		{"1.5m", 1500000},
		{"1.5k", 1500},
		{"0.5k", 500},
		{"1.0k", 1000},
		{"1.000k", 1000},
		{"1.500000m", 1500000},
		{"0.000001m", 1},
		{"1.123456m", 1123456},
		{"  42  ", 42},
		{"\t7k\n", 7000},
		{"9223372036854775807", math.MaxInt64},
		{"9223372036854m", 9223372036854000000},
		{"9223372036854775k", 9223372036854775000},
	}
	for _, tt := range valid {
		t.Run("ok/"+tt.in, func(t *testing.T) {
			got, err := ParseCount(tt.in)
			if err != nil || got != tt.want {
				t.Fatalf("ParseCount(%q) = %d, %v; want %d", tt.in, got, err, tt.want)
			}
		})
	}
	invalid := []string{
		"", "   ", "0", "0k", "0.0k", "-1", "+1", "-5k", "k", "m", "abc", "1x", "1kk", "1km",
		"1.5", "1.", ".5k", ".k", "1.5.5k", "1.0005k", "1.1234567m", "1e3", "1 000", "1 k",
		"_1", "1_", "1__0", "1_k", "1._5k", "1.5_k", "9223372036854775808",
		"9223372036855m", "9223372036854776k", "99999999999999999999", "1,000", "0x10",
	}
	for _, in := range invalid {
		t.Run("bad/"+in, func(t *testing.T) {
			got, err := ParseCount(in)
			if err == nil {
				t.Fatalf("ParseCount(%q) = %d, want error", in, got)
			}
			msg := err.Error()
			if !strings.Contains(msg, `"`+in+`"`) && strings.TrimSpace(in) != "" {
				t.Fatalf("error %q does not quote input %q", msg, in)
			}
			if msg == "" || msg[0] < 'a' || msg[0] > 'z' || strings.HasSuffix(msg, ".") {
				t.Fatalf("error %q: want lowercase start, no trailing period", msg)
			}
		})
	}
}

func FuzzParseCount(f *testing.F) {
	for _, s := range []string{"1500", "500k", "2m", "1_000_000", "1.5m", "", "1.0005k", "9223372036854775807", "-1", "k", "1__0", " 3K "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseCount(s)
		if err == nil && n <= 0 {
			t.Fatalf("ParseCount(%q) = %d, nil; want > 0", s, n)
		}
	})
}
