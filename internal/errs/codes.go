package errs

import "sort"

// Info is a registry entry: a code, its default class and its title. The
// title is line 1 of the code's explain page.
type Info struct {
	Code  string
	Class Class
	Title string
}

// codes is the registry. A code is never reused or renumbered (spec §29.4);
// add new ones here, with an explain page and a golden sample.
var codes = []Info{
	{"M0001", ClassInternal, "unexpected internal error"},

	{"M1201", ClassNotFound, "pipeline not found"},
	{"M1210", ClassUser, "bad name"},
	{"M1301", ClassUser, "unknown flag"},
	{"M1302", ClassUser, "an input isn't key=value"},
	{"M1303", ClassUser, "no such input"},
	{"M1305", ClassUser, "an argument isn't one of its values"},
	{"M1306", ClassUser, "unknown command"},
	{"M1308", ClassUser, "the command needs an argument"},
	{"M1309", ClassUser, "required input missing"},
	{"M1310", ClassNotFound, "unknown error code"},
	{"M1311", ClassUser, "stdin line is not valid JSON"},
	{"M1312", ClassUser, "unexpected argument"},

	{"M2003", ClassRefused, "cannot read or write a file"},
	{"M2101", ClassUser, "YAML parse error"},
	{"M2110", ClassUser, "diagram syntax error"},
	{"M2111", ClassUser, "diagram feature outside the v1 subset"},
	{"M2302", ClassUser, "the diagram needs a newer mill"},

	{"M3001", ClassUser, "unknown key"},
	{"M3002", ClassUser, "required key missing"},
	{"M3010", ClassUser, "unknown part"},
	{"M3011", ClassUser, "unknown port"},
	{"M3012", ClassUser, "unknown node in expression"},
	{"M3013", ClassUser, "unknown input in expression"},
	{"M3020", ClassUser, "cycle outside a loop"},
	{"M3021", ClassUser, "ambiguous input"},
	{"M3101", ClassUser, "expression error"},

	{"M3201", ClassUser, "invalid setting value"},

	{"M4101", ClassBudget, "token budget exceeded"},
	{"M4201", ClassTimeout, "node timed out"},

	{"M5101", ClassNotFound, "plugin or part not found"},
	{"M5201", ClassUser, "part failed"},
	{"M5202", ClassInternal, "part broke the parts contract"},
	{"M5203", ClassUser, "assertion failed"},

	{"M6101", ClassNotFound, "agent CLI not installed"},
	{"M6201", ClassRateLimited, "agent rate limited"},
	{"M6202", ClassAuth, "agent not signed in"},
	{"M6203", ClassTransient, "agent provider unavailable"},
	{"M6204", ClassRateLimited, "agent usage limit reached"},
	{"M6300", ClassAgent, "agent failed"},

	{"M8002", ClassUser, "invalid config setting value"},
}

var registry = func() map[string]Info {
	m := make(map[string]Info, len(codes))
	for _, c := range codes {
		if _, dup := m[c.Code]; dup {
			panic("errs: duplicate code " + c.Code)
		}
		m[c.Code] = c
	}
	return m
}()

// Lookup returns the registry entry for code.
func Lookup(code string) (Info, bool) {
	i, ok := registry[code]
	return i, ok
}

// All returns every registered code, sorted by code.
func All() []Info {
	out := append([]Info(nil), codes...)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Area is a code range of spec §29.4.
type Area struct {
	Prefix string // "M1"
	Name   string // "cli"
	Title  string
}

// Areas lists the code ranges in order.
func Areas() []Area {
	return []Area{
		{"M0", "internal", "Internal: a bug in mill"},
		{"M1", "cli", "CLI, selectors, arguments"},
		{"M2", "files", "Files and pipelines"},
		{"M3", "lint", "Lint and expressions"},
		{"M4", "runs", "Runs and scheduling"},
		{"M5", "parts", "Parts and plugins"},
		{"M6", "agents", "Agents"},
		{"M7", "daemon", "Daemon and protocol"},
		{"M8", "config", "Config"},
		{"M9", "security", "Security, trust, secrets"},
	}
}
