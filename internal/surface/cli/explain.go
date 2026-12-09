package cli

import (
	"strings"

	"github.com/TristanBietsch/mill/internal/errs"
	"github.com/TristanBietsch/mill/internal/surface/cli/core"
)

const explainUsage = "mill explain <code>  ·  mill explain --list [--area <name>]"

// explainRow is one --list --json line.
type explainRow struct {
	Code  string     `json:"code"`
	Class errs.Class `json:"class"`
	Title string     `json:"title"`
	Area  string     `json:"area"`
}

// explainCmd implements `mill explain` (spec §29.5).
func explainCmd(o core.IO, args []string) int {
	var code, area string
	var list bool
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		switch {
		case a == "--json":
		case a == "--list":
			list = true
		case a == "--area":
			if len(args) == 0 {
				return o.Fail(errs.New("M1308", "--area needs a value").WithHelp(explainUsage))
			}
			area, args = args[0], args[1:]
		case strings.HasPrefix(a, "-"):
			return o.Fail(errs.New("M1301", "unknown flag %q", a).
				Suggest(errs.Nearest(a, []string{"--list", "--area", "--json"})...).WithHelp(explainUsage))
		case code != "":
			return o.Fail(errs.New("M1312", "unexpected argument %q", a).WithHelp(explainUsage))
		default:
			code = a
		}
	}

	switch {
	case list && code != "":
		return o.Fail(errs.New("M1312", "unexpected argument %q", code).WithHelp(explainUsage))
	case list || area != "":
		return explainList(o, area)
	case code == "":
		return o.Fail(errs.New("M1308", "no error code given").WithHelp(explainUsage))
	}

	page, ok := errs.Explain(code)
	if !ok {
		all := errs.All()
		known := make([]string, len(all))
		for i, in := range all {
			known[i] = in.Code
		}
		return o.Fail(errs.New("M1310", "no error code %q", code).
			Suggest(errs.Nearest(errs.Normalize(code), known)...).WithHelp("mill explain --list"))
	}
	if o.JSON {
		in, ok := errs.Lookup(errs.Normalize(code))
		if !ok { // a retired code: its page, no class
			in.Code, in.Title = errs.Normalize(code), "retired"
		}
		a, _ := errs.AreaOf(in.Code)
		return lineOrFail(o, struct {
			explainRow
			Page string `json:"page"`
		}{explainRow{in.Code, in.Class, in.Title, a.Name}, page})
	}
	o.Text("%s\n", page)
	return exitOK
}

// explainList prints every code, or the codes of one area.
func explainList(o core.IO, area string) int {
	prefix := ""
	if area != "" {
		var names []string
		for _, a := range errs.Areas() {
			names = append(names, a.Name)
			if a.Name == area {
				prefix = a.Prefix
			}
		}
		if prefix == "" {
			return o.Fail(errs.New("M1303", "no area %q", area).
				Suggest(errs.Nearest(area, names)...).WithHelp("areas: " + strings.Join(names, ", ")))
		}
	}
	for _, in := range errs.All() {
		if !strings.HasPrefix(in.Code, prefix) {
			continue
		}
		if o.JSON {
			a, _ := errs.AreaOf(in.Code)
			if code := lineOrFail(o, explainRow{in.Code, in.Class, in.Title, a.Name}); code != exitOK {
				return code
			}
			continue
		}
		o.Text("%s  %-12s  %s\n", in.Code, in.Class, in.Title)
	}
	return exitOK
}

// lineOrFail writes v as a JSON line and returns the exit code.
func lineOrFail(o core.IO, v any) int {
	if err := o.Line(v); err != nil {
		return o.Fail(err)
	}
	return exitOK
}
