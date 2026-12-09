package errs_test

import (
	"errors"
	"time"

	"github.com/TristanBietsch/mill/internal/errs"
)

// samples returns one representative error per registered code, written the
// way the code that raises it writes it. TestGolden pins their output.
func samples() []*errs.Error {
	const (
		diagram = "nightly.mmd"
		spec    = "nightly.lua"
		usage   = "mill run <pipeline.mmd> [--input k=v]... [--stdin] [--json] [--store <dir>]"
	)
	return []*errs.Error{
		errs.Internal(errors.New("store: unexpected end of events.jsonl")),

		errs.New("M1201", "pipeline file not found").At("nightyl.mmd", 0, 0).
			Note("looked in  the current directory").
			WithHelp("mill run <pipeline.mmd>"),
		errs.New("M1210", `pipeline name "Nightly Sweep" must be lowercase kebab-case`).
			WithHelp("use lowercase letters, digits and dashes, e.g. nightly-sweep"),
		errs.New("M1301", `unknown flag "--jsno"`).Suggest("--json").WithHelp(usage),
		errs.New("M1302", `--input "repo" is not key=value`).WithHelp("--input name=value"),
		errs.New("M1303", `unknown input "rpo"`).Suggest("repo").WithHelp("known inputs: agent, notes, repo"),
		errs.New("M1305", `--budget-tokens "lots" is not a token count`).
			WithHelp(`invalid count "lots": want a positive whole number such as 1500, 500k, 2m or 1_000_000`),
		errs.New("M1306", `unknown command "rnu"`).Suggest("run").WithHelp("mill run <pipeline.mmd>"),
		errs.New("M1308", "no pipeline file given").WithHelp(usage),
		errs.New("M1309", `input "repo" is required`).WithHelp("pass it with --input repo=<value>"),
		errs.New("M1310", `no error code "M9999"`).Suggest("M0001").WithHelp("mill explain --list"),
		errs.New("M1311", "--stdin line 3 is not valid JSON").
			WithHelp("one JSON value per line, or pass --text for plain lines"),
		errs.New("M1312", `unexpected argument "extra.mmd"`).WithHelp("mill run takes one pipeline file"),
		errs.Wrap(errors.New("exit status 1"), "M1313", `the editor "vim" failed`),

		errs.Wrap(errors.New("open nightly.mmd: permission denied"), "M2003", "cannot read pipeline file").
			At(diagram, 0, 0),

		errs.New("M2110", `the shape is not closed: expected ']'`).At(diagram, 4, 10).
			Src("    fetch[Fetch feeds"),
		errs.New("M2111", `the link "==>" is not in the v1 subset; use -->, -.-> or -->|port|`).At(diagram, 7, 11).
			Src("    fetch ==> sum").
			WithHelp("v1 reads: flowchart TD|LR, id[ ] id( ) id{ } id([ ]), subgraph … end, -->, -.->, -->|port|, %% comments"),
		errs.New("M2120", "`os` is not available in a spec file: it holds data, with only string, table and math").
			At(spec, 4, 3).Src(`  local host = os.getenv("HOST")`),
		errs.New("M2130", "the diagram has no spec file next to it").At(diagram, 0, 0).
			WithHelp("write nightly.lua, or start a pair with mill new <name>"),
		errs.New("M2205", `pipeline "triage" already exists`).At(".mill/pipelines/triage.mmd", 0, 0).
			WithHelp("pick another name, or delete .mill/pipelines/triage.mmd first"),
		errs.New("M2302", "the diagram needs mill format 2; this mill reads format 1").At(diagram, 1, 10).
			Src("%% mill: 2").WithHelp("upgrade mill"),

		errs.New("M3001", `unknown key "retries"`).At(spec, 9, 27).
			Src(`    scan = { uses = "sh", retries = 3 },`).WithSpan(7).
			WithHelp("allowed here: uses, with, model, mode, concurrency, when, on_error, io, retry, timeout"),
		errs.New("M3002", `node "scan" is missing required key "uses"`).At(spec, 8, 5).
			Src(`    scan = { with = { run = "./scan.sh" } },`).WithHelp(`add uses = "sh", "agent" or "stdout"`),
		errs.New("M3011", `node "test" (check) has no port "fail"`).At(diagram, 9, 10).
			Src("    test -->|fail| fix").WithSpan(3).WithHelp("ports: true, false"),
		errs.New("M3012", `unknown node "scann" in expression`).At(spec, 10, 61).
			Src(`    triage = { uses = "agent", with = { prompt = "${{ nodes.scann.items }}" } },`).
			WithSpan(5).Suggest("nodes.scan"),
		errs.New("M3013", `unknown input "rpo" in expression`).At(spec, 8, 64).
			Src(`    scan = { uses = "sh", with = { run = "./scan.sh ${{ inputs.rpo }}" } },`).
			WithSpan(3).Suggest("inputs.repo"),
		errs.New("M3020", "cycle in the diagram: scan → triage → scan").At(diagram, 8, 12).
			Src("    triage --> scan").WithSpan(3).
			WithHelp("remove the edge triage --> scan; repeat work inside one node instead"),
		errs.New("M3022", `node "lint" has no edges`).At(diagram, 6, 5).
			Src("    lint[Lint]").WithSpan(4).WithHelp("connect it, or delete it"),
		errs.New("M3024", `node "notify" is unreachable: "stop" never emits items`).At(diagram, 7, 5).
			Src("    notify[Notify]").WithSpan(6).WithHelp("connect it after a node that emits items"),
		errs.New("M3030", `port "false" of node "test" is not read by any node`).At(diagram, 4, 5).
			Src("    test{Tests pass?}").WithSpan(4).
			WithHelp("draw an edge from it, test -->|false| <node>, or ignore this warning: items sent there are dropped"),
		errs.New("M3060", `node "publish" has no spec`).At(diagram, 5, 5).
			Src("    publish[Publish]").WithSpan(7).
			WithHelp(`add publish = { uses = "…" } to nodes in nightly.lua`),
		errs.New("M3061", `spec "publsh" has no node in the diagram`).At(spec, 12, 5).
			Src(`    publsh = { uses = "sh", with = { run = "./publish.sh" } },`).WithSpan(6).Suggest("publish"),
		errs.New("M3062", "the edge test --> stop leaves a diamond and has no label").At(diagram, 9, 10).
			Src("    test --> stop").WithSpan(3).WithHelp("label it with a port of test: test -->|true| stop; ports: true, false"),
		errs.New("M3063", `node "test" is a diamond, but its part "sh" has no branch ports`).At(diagram, 4, 5).
			Src("    test{Tests pass?}").WithSpan(4).WithHelp("draw it as test[label], or use check, if or assert"),
		errs.New("M3064", `stadium "done" has edges in and out`).At(diagram, 6, 5).
			Src("    done([done])").WithSpan(4).
			WithHelp("a start has only edges out and an end only edges in; draw it as id[label] to make it a node"),
		errs.New("M3065", `subgraph "notify" is a sub-pipeline, which mill cannot run yet`).At(diagram, 10, 5).
			Src("    subgraph notify [Notify]").WithSpan(8).
			WithHelp("move its nodes out of the subgraph to run it; validate accepts it"),
		errs.New("M3067", `node "notify" reads nodes.lint, but "lint" is not upstream of it in the diagram`).
			At(spec, 14, 60).Src(`    notify = { uses = "sh", with = { run = "echo ${{ nodes.lint.item }}" } },`).
			WithSpan(4).WithHelp("add an order edge: lint -.-> notify"),
		errs.New("M3101", "expression ${{ 1 + }} failed: syntax error").At(spec, 8, 48).
			Src(`    scan = { uses = "sh", with = { run = "echo ${{ 1 + }}" } },`),

		errs.New("M3004", "`mode` must be batch or each, not \"stream\"").At(spec, 10, 40).
			Src(`    triage = { uses = "agent", mode = "stream" },`),
		errs.New("M3206", `part "approve" waits for a person; a pipeline never does`).At(spec, 9, 22).
			Src(`    gate = { uses = "approve" },`).WithSpan(7).WithHelp("replace it with a handoff"),

		errs.New("M3010", `unknown part "sj"`).At(spec, 8, 22).
			Src(`    scan = { uses = "sj", with = { run = "./scan.sh" } },`).WithSpan(2).Suggest("sh"),
		errs.New("M4101", "token budget 500000 reached (512340 used)").
			WithHelp("raise it: mill run … --budget-tokens <n>, or budget.max_tokens in the spec file"),
		errs.New("M4201", `node "triage" timed out after 30m0s`).InNode("triage").
			WithHelp("raise it with `timeout` on the node"),
		errs.New("M5101", `node "scan" uses unknown part "sj"`).InNode("scan"),
		errs.New("M5201", `node "scan" failed: exit status 2`).InNode("scan"),
		errs.Wrap(errors.New(`item: {"risk":"high","files":12}`), "M5203",
			`node "scope": assertion failed: ${{ item.risk != "high" }}`).InNode("scope").
			WithHelp("to keep going, add `[\"else\"] = \"route\"` (items go to the else port) or `[\"else\"] = \"drop\"`"),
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
