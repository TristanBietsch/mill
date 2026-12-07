package errs_test

import (
	"errors"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
)

// samples returns one representative error per registered code, written the
// way the code that raises it writes it. TestGolden pins their output.
func samples() []*errs.Error {
	const file = "nightly.mill.yaml"
	return []*errs.Error{
		errs.Internal(errors.New("store: unexpected end of events.jsonl")),

		errs.New("M1201", "pipeline file not found").At("nightly.mil.yaml", 0, 0).
			Note("looked in  the current directory").
			WithHelp("mill run <pipeline.mill.yaml>"),
		errs.New("M1210", `pipeline name "Nightly Sweep" must be kebab-case`).At(file, 2, 7).
			Src("name: Nightly Sweep").WithHelp("use lowercase letters, digits and dashes: nightly-sweep"),
		errs.New("M1301", `unknown flag "--jsno"`).Suggest("--json").
			WithHelp("mill run <pipeline.mill.yaml> [--input k=v]... [--stdin] [--json] [--store <dir>]"),
		errs.New("M1302", `--input "repo" is not key=value`).WithHelp("--input name=value"),
		errs.New("M1303", `unknown input "rpo"`).Suggest("repo").WithHelp("known inputs: agent, notes, repo"),
		errs.New("M1305", `--budget-tokens "lots" is not a token count`).
			WithHelp(`invalid count "lots": want a positive whole number such as 1500, 500k, 2m or 1_000_000`),
		errs.New("M1306", `unknown command "rnu"`).Suggest("run").WithHelp("mill run <pipeline.mill.yaml>"),
		errs.New("M1308", "no pipeline file given").
			WithHelp("mill run <pipeline.mill.yaml> [--input k=v]... [--stdin] [--json] [--store <dir>]"),
		errs.New("M1309", `input "repo" is required`).WithHelp("pass it with --input repo=<value>"),
		errs.New("M1310", `no error code "M9999"`).Suggest("M0001").WithHelp("mill explain --list"),
		errs.New("M1311", "--stdin line 3 is not valid JSON").
			WithHelp("one JSON value per line, or pass --text for plain lines"),
		errs.New("M1312", `unexpected argument "extra.yaml"`).WithHelp("mill run takes one pipeline file"),

		errs.Wrap(errors.New("open nightly.mill.yaml: permission denied"), "M2003", "cannot read pipeline file").
			At(file, 0, 0),
		errs.New("M2101", "YAML parse error: mapping values are not allowed in this context").At(file, 12, 9).
			Src("    run: echo: hi"),
		errs.New("M2110", `the shape is not closed: expected ']'`).At("nightly.mmd", 4, 10).
			Src("    fetch[Fetch feeds"),
		errs.New("M2111", `the link "==>" is not in the v1 subset; use -->, -.-> or -->|port|`).At("nightly.mmd", 7, 11).
			Src("    fetch ==> sum").
			WithHelp("v1 reads: flowchart TD|LR, id[ ] id( ) id{ } id([ ]), subgraph … end, -->, -.->, -->|port|, %% comments"),
		errs.New("M2302", "the diagram needs mill format 2; this mill reads format 1").At("nightly.mmd", 1, 10).
			Src("%% mill: 2").WithHelp("upgrade mill"),

		errs.New("M3001", `unknown key "retries" in node "scan"`).At(file, 9, 5).
			Src("    retries: 3").WithHelp("allowed keys: uses, with, in, io"),
		errs.New("M3002", `node "scan" is missing "uses"`).At(file, 8, 3).Src("  scan:"),
		errs.New("M3011", `node "test" (check) has no port "fail"`).At(file, 22, 9).
			Src("    in: test.fail").WithHelp("in: test.true  ·  in: test.false"),
		errs.New("M3012", `unknown node "scann" in expression`).At(file, 14, 21).
			Src("      prompt: ${{ nodes.scann.items }}").Suggest("nodes.scan"),
		errs.New("M3013", `unknown input "rpo" in expression`).At(file, 10, 17).
			Src("      dir: ${{ inputs.rpo }}").Suggest("inputs.repo"),
		errs.New("M3020", "cycle: scan → triage → scan").At(file, 8, 3).Src("  scan:"),
		errs.New("M3021", `node "report" has two upstream nodes and no "in"`).At(file, 20, 3).
			Src("  report:").WithHelp("in: [scan, triage]"),
		errs.New("M3101", "expression ${{ 1 + }} failed: syntax error").At(file, 10, 17).
			Src("      run: echo ${{ 1 + }}"),

		errs.New("M3201", "`mode` must be batch or each, not \"stream\"").At(file, 11, 11).Src("    mode: stream"),

		errs.New("M3010", `unknown part "sj"`).At(file, 9, 11).Src("    uses: sj").Suggest("sh"),
		errs.New("M4101", "token budget 500000 reached (512340 used)").
			WithHelp("raise it: mill run … --budget-tokens <n>, or budget.max_tokens in the pipeline"),
		errs.New("M4201", `node "triage" timed out after 30m0s`).InNode("triage").
			WithHelp("raise it with `timeout:` on the node"),
		errs.New("M5101", `node "scan" uses unknown part "sj"`).InNode("scan"),
		errs.New("M5201", `node "scan" failed: exit status 2`).InNode("scan"),
		errs.Wrap(errors.New(`item: {"risk":"high","files":12}`), "M5203",
			`node "scope": assertion failed: ${{ item.risk != "high" }}`).InNode("scope").
			WithHelp("to keep going, add `else: route` (items go to the else port) or `else: drop`"),
		errs.New("M5202", "part sh ended without Done or Fail").InNode("scan"),

		errs.New("M6101", "claude not found on PATH").InNode("triage").
			WithHelp("set PATH in your crontab (PATH=/opt/homebrew/bin:/usr/bin:/bin) or in the step environment"),
		rateLimited(),
		errs.Wrap(errors.New("Invalid API key · Please run /login"), "M6202", `agent "claude" is not signed in`).
			InNode("triage").WithHelp("run claude once by hand to sign in"),
		transient(),
		errs.Wrap(errors.New("Claude AI usage limit reached|1765000000"), "M6204", `agent "claude" hit its usage limit`).
			InNode("triage").WithHelp("the plan's usage limit resets later; rerun then, or use another agent"),
		errs.Wrap(errors.New("exit 1: not signed in"), "M6300", `agent "claude" failed`).InNode("triage").
			WithHelp("run the agent by hand to check it is installed and signed in"),

		errs.New("M8002", `setting MILL_MAX_CONCURRENT_AGENTS="abc" is not a whole number from 1 to 64`).
			WithHelp("set MILL_MAX_CONCURRENT_AGENTS to a number from 1 to 64 (default 4), or unset it"),
	}
}

// rateLimited is how agents.Normalize writes a rate limit from a read-only agent.
func rateLimited() *errs.Error {
	e := errs.Wrap(errors.New(`API Error: 429 {"type":"error","error":{"type":"rate_limit_error"}}`), "M6201",
		`agent "claude" is rate limited`).InNode("triage")
	e.Retryable, e.RetryAfter = true, 30*time.Second
	return e
}

// transient is how agents.Normalize writes a provider outage from a read-only agent.
func transient() *errs.Error {
	e := errs.Wrap(errors.New(`API Error: 529 {"type":"error","error":{"type":"overloaded_error"}}`), "M6203",
		`agent "claude" provider is unavailable`).InNode("triage")
	e.Retryable = true
	return e
}
