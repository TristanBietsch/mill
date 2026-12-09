package errs

import (
	"strings"
	"testing"
)

func TestRetired_NeverRegistered(t *testing.T) {
	for code, page := range retired {
		if _, ok := registry[code]; ok {
			t.Errorf("%s is retired but registered in codes.go", code)
		}
		if got, ok := Explain(strings.ToLower(code)); !ok || got != page {
			t.Errorf("Explain(%s) does not return the retired page", code)
		}
		lines := strings.Split(page, "\n")
		if !strings.HasPrefix(lines[0], code+"  retired: ") || !strings.Contains(page, "\nFix\n") {
			t.Errorf("%s: want a %q title line and a Fix section", code, code+"  retired: <title>")
		}
		for i, l := range lines {
			if len([]rune(l)) > 80 {
				t.Errorf("%s: line %d is over 80 columns", code, i+1)
			}
		}
	}
}
