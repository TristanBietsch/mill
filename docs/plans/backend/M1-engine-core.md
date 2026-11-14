# M1: Engine core, local mode

Status: in progress (slice A built 2026-11-13, awaiting PR review; slice B built 2026-11-13 on `feat/M1b-parts`, awaiting PR review; slice C built 2026-11-13 on `feat/M1c-engine`, awaiting PR review; slice D built 2026-11-13 on `feat/M1d-reliability`, awaiting PR review). Date: 2026-11-13.
Spec: [milestones.md § M1](milestones.md#m1--engine-core-local-mode), scope trimmed by [../headless-1.0.md](../headless-1.0.md) §2. Slice A: spec [§29](../../spec/29-errors.md), [§17.2](../../spec/17-cli.md#172-exit-codes), [errors.md](errors.md), [layers.md](layers.md) §3, §8.

> **For agentic workers:** work through this plan task by task (subagent-driven or inline). Steps use checkboxes (`- [ ]`).

**Goal:** Grow the M0 prototype into the real engine behind `mill run --local`: the error system, the full parts protocol, a scheduler with `batch` and `each`, retries, budgets, cancel, agents with normalized errors, and Lua config.

**Start condition:** M0 code complete (branch `feat/M0-weekend-prototype`). M1 branches stack on it until the M0 PR merges, then rebase onto `main`.

## Slices

M1 is about 10 days. It ships as six slices, one branch and one PR each, each ending with `make check` green and `mill run` still working. A slice's tasks are written into this file just before the slice starts, with what the slice before it taught.

| Slice | Scope | Size | Branch |
|---|---|---|---|
| **A** Errors | `errs.Error` with class, where, suggestions, cause; code registry; human and JSON rendering; exit codes by class; `surface/cli/core` output kit; `mill explain`; `errors-check` in the gate | 2 d | `feat/M1a-errors` |
| **B** Parts | Full `partproto` (Open/Session/Emitter), loopback, conformance suite; parts `exec`, `check`, `map`, `filter`, `take`, `split`, `jq`, `if`, `assert`, `fail`, `noop`, `stdin`; `io: envelope` | 2 d | `feat/M1b-parts` |
| **C** Engine | `core/event`, `core/fold`, run actor, scheduler with slot pools; `runner/local` with process groups; `batch` and `each` with `concurrency`; `when`; skipped propagation; `on_error`; `fail_fast` | 2.5 d | `feat/M1c-engine` |
| **D** Reliability | Retries with backoff, timeouts, budgets, cancel and teardown; store group commit, item commit protocol, `store/cas`, `run.lock`; `redact` and the `env` secrets backend | 1.5 d | `feat/M1d-reliability` |
| **E** Agents and config | Agent registry in Go, `codex`, usage, error normalization (T3), structured output; Lua `init.lua`, settings registry, `config get --why` | 1.5 d | `feat/M1e-agents-config` |
| **F** CLI and exit | `--local`, `--each`, `--dry-run`, `mill lint`, `mill runs --store`; example suite; `morning-brief-lite`; `mlog` and the `metrics` registry; M1 fitness functions and coverage floors | 1 d | `feat/M1f-cli` |

Order is A, B, C, D, E, F. A goes first because spec §28 puts the error system before the first command, and every later slice creates errors.

## Global constraints

- Everything in the M0 plan's Global Constraints still holds unless a line below changes it.
- **Layering:** `errs` is L0 and imports nothing internal. `surface/cli/core` is L7 and imports only L0–L2. Add `internal/surface/cli/core 7` to `internal/archtest/layers.txt`.
- **Owned concerns:** after slice A, only `surface/cli/core` and `cmd/*` write to the process streams. The forbidigo exclusion moves from `internal/surface/cli/` to `internal/surface/cli/core/`.
- **Errors (errors.md §1):** created with `errs.New` or `errs.Wrap` only; no `&errs.Error{}` literals outside `internal/errs`. A code must be in the registry or `New` panics (tests catch it). Never match on message text.
- Headlines: lowercase start, no trailing period, under 100 characters (spec §29.1 rule 5). A test checks every registry title and every golden.
- TDD, hermetic tests, synthetic data, signed Conventional Commits, one PR per slice with an independent review.

## Slice A: errors

**Architecture:** `errs` (L0) holds the type, the classes, the registry (`codes.go`: code → class, title), the pure renderers (`Human`, `JSON`), the class → exit-code map and the embedded explain pages. `surface/cli/core` (L7) is the output kit: it owns the streams, turns any `error` into output and an exit code (translation point T8), and converts an uncoded error to `M0001`. `surface/cli` gains `mill explain`. `internal/errs/errscheck` is a test-only package that scans the module's source and fails the gate when a code, page or golden is missing.

**Not in slice A:** redaction of rendered errors (slice D, with `redact`); the source-line caret (`^^^^^`) and `= did you mean` gutter lines for lint diagnostics (slice F, with `mill lint`; A keeps M0's file:line:col block and source line); color; `docs/errors/` generation (1.x); `--verbose` full cause chain (slice F).

### Review focus

1. **Exit codes change.** M0 mapped by code prefix (M1–M3 → 5). Slice A maps by class (spec §29.6): a missing pipeline file (`M1201`, `not_found`) now exits **2**, not 5. Test: `run_errors.txtar` expects `exit 2` for the missing file and 5 for a bad flag.
2. **Uncoded error at the boundary** (errors.md rule 4): a plain `errors.New("boom")` reaching `core.Fail` prints `error[M0001]: internal error: this is a bug in mill`, keeps `boom` as `caused by:`, exits 1. Test: `TestFail_UncodedBecomesInternal`.
3. **`--json` failure goes to stdout as one object** (§29.3) and stderr stays empty of the error body. Test: `run_json.txtar` pipes a failing run through `jq -e .error.code`.
4. **A wrapped `*errs.Error` keeps the inner code** when an outer layer adds context with `%w`; `errs.As` finds it. A `Wrap` with a new code shows the inner one as `caused by: … [M5201]`. Test: `TestWrap_ChainRendersThreeLevels` (a fourth level is cut with `… 1 more`).
5. **`errors-check` fails for the right reason.** Fixture tests: a code used but not registered, a registered code with no page, a page with no code, a registered code never used, a code created in a layer its range forbids (errors.md §2). Each names the code and the file.

### Decisions

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| A1 | Where rendering lives | Pure `errs.Human` / `errs.JSON` in L0; `cli/core` only writes them. One renderer for CLI now and wire, TUI later | Render in `cli/core` (errors.md T8 names `cli/core.Render`); then the daemon needs a second copy | default, agent's call (2026-11-13): errors.md's `cli/core.Render` becomes `core.Fail` calling `errs.Human` |
| A2 | Exit-code function | `errs.ExitCode(err) int` from class only (layers.md §2 puts the exit-code map in `errs`). The run state and reason → code mapping stays in `surface/cli` | errors.md's `ExitCode(err, core.State)`, which would make L0 import L1 | default, agent's call (2026-11-13) |
| A3 | M0's own codes | Keep `M1309` (required input missing), `M1311` (`--stdin` line not JSON) and `M1210` (bad pipeline name) as registered; add `M1310` (unknown error code, for `mill explain`) | Renumber into spec-listed ranges | default; all are free in the spec |
| A4 | Class of each M0 code | Table in Task A-1 | — | default |
| A5 | New code numbers `M1312` (unexpected argument), `M2003` (cannot read or write a file), `M1310` (unknown error code, `not_found`) | These numbers; codes are permanent once released | Other free numbers | default, agent's call (2026-11-13); nothing is released yet, so the user can still change them before 1.0 |
| A6 | Failed `--json` run record carries `error` | Yes, additive | Leave it out until M2 | default, agent's call (2026-11-13) |

### Independent review (2026-11-13) and what was built

A separate agent reviewed this slice against the spec, errors.md, layers.md and the M0 code before Task A-2. Its findings and what was done:

| Finding | Outcome |
|---|---|
| The layer check (E5) fails on M0 code: `engine` creates `M1309`, `M3101`, `M5101`, `M5201`; `pipeline` creates `M1210` | `internal/errs/errscheck/exceptions.txt`, each line with the slice that removes it (`M1c`); the test fails on a stale line |
| A call-site scan (E6) cannot follow codes passed through helpers such as `errAt(code, …)` | `errors-check` scans every `MXXXX` string literal in non-test source instead. No E6 |
| Unknown part at compile was `M5101` (`not_found`, exit 2); the spec's lint code is `M3010` | Compile uses `M3010` (`user`, exit 5). `M5101` stays for the engine's run-time guard |
| `M1302` meant four things | `M1302` is only "input isn't key=value" (spec). A missing argument or flag value is `M1308`; an extra argument is new code `M1312` |
| `! exec` cannot assert an exit code | `TestMainExitCodeFollowsClass` in `main_test.go` |
| forbidigo does not see `fmt.Fprint*` on injected writers | `TestNoDirectWrites` in `surface/cli` |
| Plain errors (stdin read, data dir, unreadable file) would print as "a bug in mill" | New code `M2003` (`refused`) wraps them; `ClassOf` maps a cancelled context to `cancelled` and a deadline to `timeout`. `errs.FromOS` (T1) waits for the store work in slice D |
| Agent output in headlines | Moved to the cause (`agent.go`, `output.go`) |
| No field for the spec's detail lines (`looked in …`) | `Error.Notes` and `Note()` |
| Wire and events need the §29.3 object as a value | `errs.Object` and `errs.ToObject` are exported; `JSON` uses them |
| A failed `--json` run record carried no code | The record gains `"error": {§29.3 object}` |

Deferred, with the slice that takes it: redaction of rendered errors (D); a non-panicking constructor for codes that come from Lua config or a newer daemon (E, M2); `mill explain --list --unused|--undocumented` (not planned: `errors-check` covers both in the gate); the caret line and `--verbose` chain (F).

Also as built: `errors.md` §2 gains L7 for `M2xxx` (the CLI reads files the user names). `M0001`'s help points at the issue tracker until `mill doctor --bundle` exists (M5-lite). Tasks A-1 and A-2 landed as one commit. The CLI kit is written for mill, not copied from rex: slice A needs only streams, JSON lines and error output, about 60 lines; rex's kit is revisited when selectors and tables arrive (M2).

### Task A-1: error type, classes, registry

- [x] **Files:** modify `internal/errs/errs.go`; create `internal/errs/class.go`, `internal/errs/codes.go`; modify every `&errs.Error{…}` call site (26, in `pipeline`, `expr`, `engine`, `parts/builtin/*`, `agents`, `surface/cli`, `surface/cli/local`).
- [x] **Interfaces produced:**
  ```go
  type Class string // user not_found ambiguous conflict refused unreachable transient rate_limited auth timeout budget cancelled agent internal
  type Where struct{ File string; Line, Col int; Source, Pipeline, Node, Run, Part, Setting string }
  type Error struct {
      Code string; Class Class; Message string; Where Where
      Suggestions, Help []string; Retryable bool; RetryAfter time.Duration; Cause error
  }
  func New(code string, format string, args ...any) *Error             // class from the registry
  func Wrap(cause error, code string, format string, args ...any) *Error
  func (e *Error) At(file string, line, col int) *Error                 // chainable setters:
  func (e *Error) Src(line string) *Error                               //   At, Src, InNode, WithHelp, Suggest, WithClass
  func (e *Error) InNode(id string) *Error
  func (e *Error) WithHelp(cmds ...string) *Error
  func (e *Error) Suggest(s ...string) *Error
  func (e *Error) Error() string; func (e *Error) Unwrap() error
  func As(err error) (*Error, bool)
  func ClassOf(err error) Class                                          // internal when no *Error in the chain
  type Info struct{ Code string; Class Class; Title string }
  func Lookup(code string) (Info, bool); func All() []Info               // sorted by code
  func Nearest(want string, have []string) []string                      // edit distance ≤ 2, best first, max 3
  ```
  `New` and `Wrap` take the class from the registry (one place decides a code's class; errors.md's signatures pass it at each call site, which lets two sites disagree). An unregistered code panics.
- [x] **Registry (A4):** `M0001` internal · `M1201` not_found · `M1210` user · `M1301` `M1302` `M1303` `M1306` `M1309` `M1311` user · `M1310` not_found · `M2101` user · `M3001` `M3002` `M3012` `M3013` `M3020` `M3021` `M3101` user · `M5101` not_found · `M5201` user · `M6101` not_found · `M6300` agent.
  `M5201` (part failed) has no single right class: it depends on why the part failed. The registry default is `user` (not retried, which is right for a shell command that exits non-zero), and `func (e *Error) WithClass(c Class) *Error` lets a call site override it; slice D sets it from the part's `Fail{class}`. A failed run's exit code comes from the run state (1), never from this class (Task A-3).
- [x] **Tests (first):** `TestNew_UnregisteredPanics`, `TestNew_ClassFromRegistry`, `TestWrap_UnwrapAndAs` (through two `fmt.Errorf("%w")` layers), `TestClassOf_PlainIsInternal`, `TestRegistry_SortedUniqueTitlesFollowRules` (lowercase start, no period, < 100 chars), `TestNearest` (`isue-to-pr` → `issue-to-pr`; nothing within 2 → empty).
- [x] **Acceptance:** `go build ./... && go test ./...` green with all call sites migrated; `grep -rn 'errs.Error{' internal --include=*.go | grep -v internal/errs/` is empty.
- [x] **Commit** `feat(errs): classes, where, causes and the code registry`.

### Task A-2: human and JSON rendering, exit codes

- [x] **Files:** create `internal/errs/render.go`, `internal/errs/exit.go`, `internal/errs/testdata/golden/M*.txt` and `M*.json`; modify `internal/errs/errs.go` (remove `Format`, old `ExitCode`).
- [x] **Interfaces produced:** `func Human(err error) string` · `func JSON(err error) []byte` (the §29.3 object wrapped in `{"error":…}`, one line, keys in spec order, `"docs":"mill explain <code>"`, `"cause"` nested or `null`) · `func ExitCode(err error) int` (§29.6 table; `nil` → 0) · `func Internal(cause error) *Error` (M0001 with help `mill doctor --bundle`).
- [x] **Human shape:** line 1 `error[CODE]: message`; then the `┌─ file:line:col` block and source line as M0 when `Where.File` is set; then `  caused by: <msg>   [<code>]` per cause, up to three, then `  … N more`; then `  did you mean  a, b`; then `  help: h1  ·  h2  ·  mill explain CODE` (the explain hint is always last, on every code).
- [x] **Tests (first):** `TestGolden` (one sample error per registered code, defined in `samples_test.go`; `-update` flag rewrites), `TestHuman_PlainErrorBecomesInternal`, `TestWrap_ChainRendersThreeLevels`, `TestJSON_ShapeMatchesSpec` (decode into a struct with every §29.3 field, `DisallowUnknownFields`), `TestExitCode_ByClass` (all 14 classes).
- [x] **Acceptance:** goldens exist for every registered code in both forms.
- [x] **Commit** `feat(errs): human and JSON rendering, exit codes by class`.

### Task A-3: the CLI output kit

- [x] **Files:** create `internal/surface/cli/core/core.go`, `core_test.go`; modify `internal/surface/cli/main.go`, `run.go`, `.golangci.yml` (forbidigo exclusion path and messages), `internal/archtest/layers.txt`, testscripts under `internal/surface/cli/testdata/script/`.
- [x] **Interfaces produced:**
  ```go
  type IO struct{ In io.Reader; Out, Err io.Writer; JSON bool }
  func (o IO) Fail(err error) int      // human → Err, or JSON → Out when o.JSON; uncoded → errs.Internal; returns errs.ExitCode
  func (o IO) Line(v any) error        // one JSON value + "\n" on Out
  func (o IO) Text(format string, args ...any)   // Out
  func (o IO) Note(format string, args ...any)   // Err (progress, warnings)
  ```
- [x] `Main` builds one `core.IO`; no `fmt.Fprint*` to stdout or stderr remains in `surface/cli` outside `core`. Unknown command → `errs.New("M1306", …).Suggest(errs.Nearest(arg, commands)...)`. A failed run with `--json` prints the run record as M0 does (it is a result, not an error object); a failure before a run exists (flags, parse, compile) prints the `{"error":…}` object.
- [x] **Tests (first):** `TestFail_Human`, `TestFail_JSONOnStdout`, `TestFail_UncodedBecomesInternal`; testscripts: missing file exits 2; `mill rnu` suggests `run`; `mill run nope.yaml --json` → `jq -e '.error.code == "M1201"'` on stdout.
- [x] **Acceptance:** `make check` green; forbidigo proves the stream rule.
- [x] **Commit** `feat(cli): output kit in cli/core, class exit codes, did-you-mean`.

### Task A-4: `mill explain`

- [x] **Files:** create `internal/errs/explain/M*.md` (one per registered code), `internal/errs/explain.go` (`//go:embed explain/*.md`), `internal/surface/cli/explain.go`, `testdata/script/explain.txtar`.
- [x] **Interfaces produced:** `func Explain(code string) (string, bool)` · `func Areas() []Area` (`{Prefix:"M1", Name:"cli"}` … from §29.4).
- [x] **Page format** (spec §29.5): line 1 `MXXXX  <registry title>`, blank, one paragraph, then any of `Common causes`, `What mill does`, `Fix`, `Example`. A test checks line 1 equals the registry title and a `Fix` section exists.
- [x] **CLI:** `mill explain M6101` prints the page on stdout, exit 0. `mill explain m6101` and `6101` work. `mill explain --list [--area <name>]` prints `CODE  class  title` rows (`--json`: one object per line). Unknown code → `M1310` with nearest codes, exit 2.
- [x] **Tests (first):** `TestExplain_EveryCodeHasPage`, `TestExplain_EveryPageHasCode`, `TestExplain_PageShape`; `explain.txtar` covers the four CLI cases.
- [x] **Commit** `feat(cli): mill explain with a page per error code`.

### Task A-5: `errors-check` in the gate

- [x] **Files:** create `internal/errs/errscheck/errscheck_test.go`, `internal/errs/errscheck/testdata/` fixtures; modify `Makefile` (`errors-check: go test ./internal/errs/errscheck/`, added to `check`), `internal/archtest/layers.txt`, `.github/workflows/*` only if `check` is not what CI runs.
- [x] **Checks** (source scan with `go/parser` over non-test files; call sites are `errs.New(` / `errs.Wrap(` with a string-literal code or a constant that resolves to one in the same package): E1 used code is registered · E2 registered code is used · E3 code has an explain page and both goldens · E4 page has a code · E5 the creating package's layer is allowed for the code's range (errors.md §2 table, with the layer from `archtest/layers.txt`). A non-literal code argument fails with E6 naming the call site.
- [x] **Tests (first):** `TestCheck_Fixtures` (one fixture tree per check, review focus 5), `TestCheck_Module` (the real module is clean).
- [x] **Acceptance:** `make check` runs `errors-check`; deleting any explain page makes it fail naming the code.
- [x] **Commit** `chore(errs): errors-check gate for codes, pages, goldens and layers`.

### Task A-6: docs

- [x] `CHANGELOG.md` (`### Added`: `mill explain`, JSON errors; `### Changed`: exit codes follow the error class), `docs/agents/HANDOFF.md` §2 and §5, `docs/plans/README.md` row for this plan, `docs/plans/backend/errors.md` (A1, A2 and the `New`/`Wrap` signatures as built).
- [x] **Commit** `docs: M1 slice A state`.
- [ ] Push, PR, independent code review (needs the user's go-ahead to push).

## Slice B: parts

**Goal:** the part contract in its final Go shape (Open, Session, Emitter), driven by the engine, with named output ports and per-item expressions; then the small built-ins that the dogfood pipelines branch and filter with.

**Architecture:** `partproto` (L1) holds the contract and the `Batch`/`Each` adapters that make a built-in a few lines. `partproto/conformance` is the behaviour suite every part must pass. `parthost` (L5) turns a part's `Fail` into an `*errs.Error` (translation point T4) and catches contract violations. `engine` (L4) opens one session per node-run, feeds it, collects items per port and stores them. `pipeline` (L2) learns `in: node.port`. Built-ins live in `parts/builtin/<id>`.

**Spec:** [§6](../../spec/06-data-model.md), [§7](../../spec/07-pipeline-format.md), [§9.3](../../spec/09-parts-and-plugins.md), [§10](../../spec/10-builtin-parts.md), [§18.7.8](../../spec/18-tui.md) (ports per part); [architecture.md §4.2](architecture.md#42-parts-partproto), [protocols.md §3](protocols.md#3-parts-protocol). **Start condition:** slice A (`feat/M1a-errors`); branch `feat/M1b-parts` stacks on it.

**Not in slice B:** the JSONL stdio transport and `partproto/loopback` (B1); `each` mode, `when`, `on_error`, skipped propagation (slice C, which owns the scheduler; B keeps M0's sequential loop); `jq` (B3); `Resume`, `Checkpoint`, `Artifact`, `Progress` on the contract (added with the first part that needs them); `M3030` unconnected-port warning (slice F, with `mill lint`); expression access to named ports (`nodes.x.ports.false.items`; `in: x.false` is the way in for now).

### Review focus

1. **Exactly one `Done` or `Fail` per session** (protocols.md §3.3 rule 1). A part that returns from `EndOfInput` without either, sends both, or emits an item after `Done` fails the node with `M5202`, never hangs and never loses the violation. Tests: `conformance` cases `OneTerminal`, `NothingAfterTerminal`; `TestHost_NoTerminalIsM5202`.
2. **Cancel.** Cancelling the run context mid-node ends the session with the node `cancelled`, kills the child process group (`sh`, `exec`, `check`, `agent`) and leaves no goroutine behind. Tests: `conformance.Cancel`, `run_signal.txtar` still passes, goleak in `engine` and `parthost` `TestMain`.
3. **Per-item fields are not evaluated up front.** `map` over zero items must not fail on `item.x`; with three items the expression sees each one. Tests: `TestMap_ZeroItems`, `TestMap_EachItem`, `TestEngine_PerItemFieldSkippedAtOpen`.
4. **Ports.** `in: check.false` gets only the `false` items; `in: check` gets `out` (empty for `if` and `check`, which have no `out`); an unknown port is a compile error `M3011` with the part's ports as help. Items are stored per port (`items/<nr>/<port>.jsonl`). Tests: `TestCompile_PortRefs`, `ports.txtar`.
5. **A failed part keeps its class and code.** `Fail{Class: rate_limited, Code: "M6201"}` surfaces as that code and class; a `Fail` with no code becomes `M5201` with the part's message as cause. Test: `TestHost_FailureTranslation`.

### Decisions

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| B1 | Stdio transport and loopback in M1 | Cut to 1.x with plugins (M9). External parts are out of 1.0 ([../headless-1.0.md](../headless-1.0.md)); the Go contract keeps protocol-shaped structs so the transport is additive | Build loopback now as milestones.md lists (about 1 day, and a JSONL codec nothing in 1.0 calls) | default, agent's call (2026-11-13) |
| B2 | Contract size | `Part{Describe, Open}`, `Session{Item, EndOfInput, Cancel, Close}`, `Emitter{Item, Log, Usage, Done, Fail}` | The full architecture.md §4.2 set now | default |
| B3 | `jq` built-in | Cut to 1.x: `sh` with the `jq` binary covers it, and it adds the `gojq` dependency | Keep (about half a day) | default, agent's call (2026-11-13) |
| B4 | `with` keys the spec does not name | `map {expr}` · `filter {where}` · `take {n}` · `split {field}` · `fail {message}` · `exec {argv, dir, ok_codes}`; from the spec: `if {cond}` · `assert {that, else}` · `check {sh \| argv, ok_codes}` | Other names | default; spec §10 gets these in the slice's doc commit |
| B5 | Unknown port code | `M3011` unknown port (free in the spec's lint table) | Reuse `M3012` | default |
| B6 | Who evaluates per-item fields | The part's manifest lists them (`PerItem: ["expr"]`); the engine leaves those templates unevaluated at open and gives the part `Host.Expr.Eval(field, item)` | The engine evaluates every field per item (wrong for batch parts) | default |

### Independent review (2026-11-13): changes to the tasks below

A separate agent reviewed slice B before any code. Where a task below disagrees with this table, the table wins.

| Finding | Change |
|---|---|
| `parthost.Run` and `Outcome` are L5; the engine (L4) cannot name them | The engine keeps the session loop (slice C needs it for `each`). `parthost.Guard(part)` wraps a part's session and emitter: it applies T4, the terminal rule (`M5202`) and the output-JSON check. `PartSource.Lookup` returns guarded parts. No `Outcome` |
| Emitting bare data loses `ws`, `files` and lineage | `Emitter.Item(port, core.Item)`. The engine fills `meta`; parents are every input of the call (one for a per-item call); `ws` is carried when all parents share it. `NodeCtx.EmitItem` lets routing parts (`if`, `assert`, `filter`) pass the input item through unchanged |
| Item after `Done`: the plan failed the node, protocols.md §3.3 says drop and log | The guard drops and logs. The conformance suite stays strict for built-ins |
| Cancel accepted a late `Done` | After `Cancel` the part must `Fail{cancelled}`; `Done` counts only if sent before. The adapter's function runs on the `EndOfInput` context, cancelled by `Cancel`. `Cancel` is safe while `Item` or `EndOfInput` blocks. `EndOfInput`'s returned error is for the transport only |
| `nodes.x.items` is empty for `if` and `check` if it reads only `out` | `nodes.x.items` is the items of every port in emit order (spec patch in B-6). A bare `in: x` on a part with no `out` port is `M3011`, with the ports as help |
| There is no node id rule, so `a.b` is a legal id today | B-3 adds it: letters, digits, `-` and `_`; a dot is refused (`M1210`, retitled "bad name") |
| Explain pages scheduled after the commit that registers the code; B-1 alone breaks the build | Each code lands with its page and golden. B-1 and B-2 are one commit |
| The engine still creates `M5201` for bad item JSON | Both JSON checks move into the guard; the `engine M5201` exception line goes |
| `Evaluator` too small | `Eval(field, item)` evaluates the field's whole subtree; `Source(field)` returns the expression text for messages. It reads a snapshot of node vars |
| B6 simpler: resolve at compile time | `pipeline.PartSet` returns the part's `Manifest`. The compiler splits `PerItem` fields off into `Node.PerItem`; the engine never asks at run time |
| `check` needs `dir` | Added |
| `items_out` becomes a per-port map | `NodeRunFinished.items_out` is `{port: n}`; the two engine tests that assert a number change |
| The conformance kit is non-test L1 code | It uses `clock.Real{}`, no third-party imports and no code literals |
| `Failure` drops cause and help | `Failure` gains `Help []string` and `Cause error`; a round-trip test covers the agent's `M6300` |
| Messages hardcode "sh, agent, stdout" | They list the registry |
| Stale docs | B-6 also updates layers.md (loopback invariant), milestones.md § M1 and architecture.md §4.2 |

| # | Decision | Answer |
|---|---|---|
| B7 | Cut `stdin`, `take`, `split` and `io: envelope` too: no dogfood pipeline uses them, and `stdin` needs engine special-casing | Cut to 1.x, agent's call (2026-11-13). `exec` stays: templating an issue title into `sh` is an injection risk. B-4 is `exec` and `check`; B-5 is `map`, `filter`, `if`, `assert`, `fail`, `noop` |
| B8 | `nodes.x.items` means every port | Yes, agent's call (2026-11-13); spec §8 patch in B-6 |

### As built (2026-11-13)

Differences from the tasks below, beyond the review table:

- **Skipping moved in from slice C.** The first end-to-end test showed a branch not taken still ran its nodes: a `fail` (or an agent) after `check.true` ran with zero items. The engine now skips a node when every input it reads is closed: a branch port with no items (`branch_not_taken`) or a skipped node (`upstream_skipped`), per engine.md §4. A plain part that emits nothing skips no one. `NodeRunFinished` carries `state: skipped` and the reason. `when`, `on_error` and `upstream_failed` stay in slice C.
- **Two packages, not one per part.** `parts/builtin/cmd` holds `exec` and `check`; `parts/builtin/data` holds `map`, `filter`, `if`, `assert`, `fail`, `noop` (`if` and `exec` cannot be Go package names). `sh` keeps its own package; the shared command handling is `parts/builtin/internal/cmdio`.
- **`assert` always declares the `else` port.** The manifest is static, so `in: x.else` compiles also when the node says `else: fail`; the port is then always empty and its reader is skipped.
- **String inputs keep their text.** `--input test=true` for a `type: string` input gave the boolean `true` (the command line reads values as JSON). The engine now keeps the typed text for string inputs. Found by the new example; recorded in `m0-findings.md`.
- **Unknown part** lists or suggests from the registry instead of naming three parts.
- B-1, B-2 and B-3 are one commit; B-4 and B-5 another.

### Task B-1: the contract

- [x] **Files:** rewrite `internal/partproto/part.go`; create `internal/partproto/adapt.go`, `internal/partproto/conformance/conformance.go`, tests.
- [x] **Interfaces produced:**
  ```go
  type Part interface {
      Describe() Manifest
      Open(ctx context.Context, req OpenRequest, out Emitter) (Session, error)
  }
  type Manifest struct {
      ID      string
      Out     []string // output ports; empty means ["out"]
      PerItem []string // with fields evaluated per item by the part (B6)
      Flags   Flags    // Idempotent, Destructive, Agent
  }
  type Session interface {
      Item(ctx context.Context, it core.Item) error
      EndOfInput(ctx context.Context) error // returns when the part has sent Done or Fail
      Cancel(reason string)
      Close() error
  }
  type Emitter interface {
      Item(port string, data json.RawMessage) error
      Log(level slog.Level, msg string, attrs ...slog.Attr)
      Usage(u core.Usage)
      Done(d DoneInfo)   // DoneInfo{ExitCode int}
      Fail(f Failure)    // Failure{Class, Code, Message, Retryable, RetryAfter, ExitCode, StderrTail, Help}
  }
  type OpenRequest struct {
      Context ContextInfo // Run, Node, NodeRun, Attempt
      With    map[string]any
      IO      string
      Env     []string
      Stdout, Stderr io.Writer // the node-run's logs
      Host    HostServices     // Expr Evaluator, Clock clock.Clock, Out io.Writer (mill's stdout, the stdout part only)
  }
  type Evaluator interface{ Eval(field string, item core.Item) (any, error) }
  func Batch(m Manifest, fn func(ctx context.Context, c *NodeCtx, in []core.Item) error) Part
  func Each(m Manifest, fn func(ctx context.Context, c *NodeCtx, it core.Item) error) Part
  // NodeCtx: Req OpenRequest; Emit(data any) error; EmitTo(port string, data any) error; Failf(...) error
  ```
  `Batch` and `Each` own the session mechanics: buffering or per-item calls, `Cancel` cancelling the function's context, a returned error becoming `Fail` (an `*errs.Error` keeps its code and class), a nil return becoming `Done`.
- [x] **Conformance** (`conformance.Run(t, part, Case{With, In, WantOut, …})`): `OneTerminal`, `NothingAfterTerminal`, `Cancel` (cancel after open → `Fail{cancelled}` or `Done` within 2 s), `DeclaredPortsOnly`, `ZeroItems`, `CloseTwice`.
- [x] **Tests (first):** adapters against a recording emitter: `TestBatch_DoneOnNil`, `TestBatch_ErrorBecomesFail`, `TestBatch_CodedErrorKeepsCodeAndClass`, `TestEach_PerItem`, `TestAdapter_CancelStopsFn`; the conformance suite run on a good fake and on four bad fakes (each must be caught).
- [x] **Commit** `feat(partproto): Open/Session/Emitter contract, adapters, conformance suite`.

### Task B-2: host and engine drive sessions

- [x] **Files:** `internal/parthost/run.go` (new), `internal/engine/engine.go`, `internal/store/rundir.go` (items per port), `internal/parts/builtin/{sh,agent,stdout}` moved to the contract, `internal/surface/cli/local/local.go`.
- [x] **Interfaces produced:** `parthost.Run(ctx, part, req, in []core.Item) (Outcome, error)` with `Outcome{Ports map[string][]json.RawMessage; ExitCode int; Usage core.Usage}`: opens, feeds, ends input, collects, enforces the terminal rule (`M5202`), translates `Fail` (T4), and on context cancel calls `Cancel` then waits a grace of 5 s on the injected clock. The engine calls it through its `PartSource` port.
- [x] Engine: skips `PerItem` fields when evaluating `with`; implements `Evaluator` over the node's compiled templates; stores every port; `NodeRunFinished` gains `items_out` per port.
- [x] Registry codes: `M5202` part broke the contract (`internal`). Remove the `engine M5201` line from `errscheck/exceptions.txt` if `parthost` now creates it.
- [x] **Tests (first):** `TestHost_NoTerminalIsM5202`, `TestHost_ItemAfterDoneIsM5202`, `TestHost_FailureTranslation`, `TestHost_CancelGrace`, `TestEngine_PerItemFieldSkippedAtOpen`; every M0 engine, `sh`, `agent` and testscript test still passes; `sh`, `agent`, `stdout` pass `conformance.Run`.
- [x] **Commit** `feat(engine): run parts through sessions, items per port`.

### Task B-3: ports in the pipeline

- [x] **Files:** `internal/pipeline/{parse,compile,spec}.go`, `internal/parthost/registry.go` (`Ports(id) []string`), `internal/engine/engine.go`.
- [x] `in:` entries are `node` or `node.port`. `Node.In` becomes `[]InRef{Node, Port string}`. `PartSet` gains `Ports(id string) []string`; an unknown port is `M3011` at the `in:` position with `help: ports of <part>: …`. A node id containing a dot is already refused by the id rule (check; add the rule if not).
- [x] **Tests (first):** `TestCompile_PortRefs` (known, unknown, default), `ports.txtar` (`if` routing to two `sh` nodes, each printing what it got).
- [x] **Commit** `feat(pipeline): in: node.port`.

### Task B-4: `exec`, `check`, `io: envelope`

- [x] `exec`: `argv` (list, required), `dir`, `ok_codes`; same `io` handling as `sh`, shared in `internal/parts/builtin/internal/cmdio` (moved out of `sh`). `check`: `sh` or `argv`, `ok_codes` (default `[0]`); emits one item `{passed, exit_code, output}` (last 64 KiB of combined output) on `true` or `false`; a command that cannot start fails the node. `io: envelope` on `sh` and `exec`: full `core.Item` JSON per line in; out lines are envelopes or bare data (protocols.md §3.2).
- [x] **Tests (first):** per part: happy path, non-zero exit, `ok_codes`, cannot start, cancel kills the group, conformance. `TestSh_Envelope`.
- [x] **Commit** `feat(parts): exec, check, io: envelope`.

### Task B-5: data and control parts

- [x] `map`, `filter`, `take`, `split`, `if`, `assert`, `fail`, `noop`, `stdin` (B4 keys). `if` and `assert` use `PerItem`. `assert else: fail` fails with `M5203` assertion failed (`user`), naming the item index and the expression's source text. `stdin` emits the run's `--stdin` items, so a pipeline can place them anywhere; the "first source gets stdin" rule stays for pipelines without it.
- [x] **Tests (first):** table tests per part, `TestMap_ZeroItems`, `TestMap_EachItem`, `TestAssert_Route`, `TestAssert_FailMessage`; conformance for each; `data_parts.txtar` end to end.
- [x] Explain pages and golden samples for `M3011`, `M5202`, `M5203`.
- [x] **Commit** `feat(parts): map, filter, take, split, if, assert, fail, noop, stdin`.

### Task B-6: docs

- [x] `docs/spec/10-builtin-parts.md` (B4 keys, as a proposed spec patch in its own commit), `examples/` (one pipeline using `check` and `if`), `CHANGELOG.md`, `docs/agents/HANDOFF.md`, this file's checkboxes, `protocols.md` §3.5 (B1).
- [x] **Commit** `docs: M1 slice B state`.
- [ ] Push, PR, independent code review (needs the user's go-ahead to push).

## Slice C: engine

**Goal:** the real run loop. Independent nodes run at the same time, `each` fans a node out over its items, `when` and `on_error` decide what runs and what a failure means, and the run's state is a fold over its events, so M2 can recover a run by replaying its log.

**Architecture:** `core/event` (L1) is the typed event catalog; `core/fold` (L1) is the pure reducer from events to run state. `engine/sched` (L4) owns slot pools. In `engine` (L4) one **run actor** goroutine owns the run: it decides readiness, writes every event and item file, and applies each event to its state through `fold`. **Workers** (one goroutine per node-run) take slots, drive the part session and report to the actor's inbox. `pipeline` (L2) learns the node keys `mode`, `concurrency`, `when`, `on_error`, `needs` and `policy.fail_fast`.

**Spec:** [§6.2](../../spec/06-data-model.md), [§7.3](../../spec/07-pipeline-format.md), [§15.2, §15.6, §15.8](../../spec/15-execution.md); [engine.md](engine.md) §3–5, §9; [concurrency.md](concurrency.md) §1–3. **Start condition:** slice B (`feat/M1b-parts`); branch `feat/M1c-engine` stacks on it.

**Not in slice C:** retries, timeouts, budgets, `cancel_grace` with a kill timer (slice D; C cancels through the session and the context as B does); cache, stream mode, sub-pipelines, loops (1.x or later milestones); `ItemsCommitted` and reading items back from files (slice D, with the item commit protocol; C keeps a finished node's items in memory as M0 does); run priority, starvation reservation and breaker holds in the scheduler (M2, M4); the `runner` indirection (C1).

### Review focus

1. **One writer.** Only the run actor appends events, writes item files and mutates run state; workers only report. Tests: `go test -race`; `TestActor_EventsAreTotalOrder` (seq strictly increasing, every `NodeRunStarted` before its `NodeRunFinished`).
2. **Replay equals live.** Folding a finished run's `events.jsonl` gives the same state the actor ended with, for done, failed, cancelled and skipped runs. Test: `TestFold_ReplayEqualsLive` over every engine test's run directory (a helper called from each test's cleanup).
3. **`each` output order is input order**, whatever order the node-runs finish in. Test: `TestEach_OutputInInputOrder` (item 0 finishes last).
4. **No leaks, no stuck slots.** Every test ends with `sched.AssertDrained` and goleak clean, including cancel mid-run and fail-fast. Tests: `TestMain` with goleak in `engine` and `engine/sched`; `TestCancel_MidEach`, `TestFailFast_CancelsSiblings`.
5. **Failure semantics** (§15.8): `on_error: fail` with `fail_fast` cancels in-flight siblings and the run fails with the first error; with `fail_fast: false` siblings finish; `continue` lets downstream run with no items from the failed node; `route` puts an error item on the `error` port. Downstream of a failure is `skipped(upstream_failed)`. Test: `TestOnError_Table`.
6. **Concurrency caps hold.** With `concurrency: 2` over 6 items, never more than 2 node-runs are live; agent parts never exceed the `agents` pool. Tests: `TestEach_ConcurrencyCap`, `TestSched_AgentPool`.

### Decisions

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| C1 | `runner/local` in M1 | Cut to the milestone that adds a second runner (container, ssh: 1.x). Parts keep starting processes through `proc` | Build the runner port now with one implementation | default, agent's call (2026-11-13) |
| C2 | Scheduler shape | `sched.Scheduler` guarded by a mutex with an ordered wait list: `Acquire(ctx, Request) (release, error)`. Same guarantees as the single goroutine in engine.md §5 (atomic multi-pool grants, no partial holds), less machinery | The goroutine-and-channels loop of engine.md §5 | default |
| C3 | Pools in C | `nodes` (16), `agents` (4), `node:<id>` (the node's `concurrency`, default 4). Parts flagged `Light` (the `data` parts) take no `nodes` slot | All eight pools of engine.md §5 | default; sizes become settings in slice E |
| C4 | `nodes.x.item` inside an `each` node-run | The first item of `x`, as in batch. Lineage lookup (spec §8) waits for the first pipeline that needs it | Implement lineage now | default |
| C5 | Node-run id for `each` | `<node>[<i>]@1`, as engine.md §4 | `<node>.<i>@1` | default |
| C6 | Nodes never started when a run fails | Downstream of the failed node: `skipped(upstream_failed)`. Others not yet started: no event; `fold` leaves them `pending` in a terminal run | Mark every unstarted node skipped | default |
| C7 | `mode: stream`, `cache`, `retry`, `timeout`, `runner`, `workspace`, `output`, `env`, `destructive`, `discard` keys | Still `M3001` unknown key until their slice or milestone | Accept and ignore | default: accepting a key that does nothing is a lie |

### Independent review (2026-11-13): changes to the tasks below

A separate agent reviewed slice C before the engine work. Where a task below disagrees with this table, the table wins.

| Finding | Change |
|---|---|
| The four events cannot support M2 recovery: no queued state, skips with no part, a zero-item `each` leaves no trace | Event set follows [storage.md](storage.md) §3: `RunCreated`, `NodeExpanded{node, count}`, `NodeRunCreated{node, attempt, item, mode, part}` (queued), `NodeRunStarted` (working; written by the actor when the worker reports its grant, and the worker waits for that before opening the part), `NodeRunFinished`, `NodeRunSkipped{node, part, reason}`, `RunFinished`. The wire shape changes; nothing reads the log before M2 |
| `Data any` lets type and payload disagree; `Seq` type mismatch | A sealed `Payload` interface gives the type; unknown types decode to `Raw`, which `fold` ignores. `Seq` is `uint64`. `store.Append` returns the stamped event and the actor folds that one |
| `Flags.Light` does not exist | Added to `partproto.Flags`; set on the `data` parts |
| Pool names and lifetime | Fixed pools come from `sched.New(sizes)`. A node's pool is `node:<run>/<node>`, sized by its first request and dropped when idle. `TestAcquire_CancelRacesGrant` added |
| A worker that selects on the context can drop its report, and the actor waits forever | A worker's report is sent unconditionally into an inbox sized for every node-run; the actor leaves its loop only when nothing is live, on every path. Slots are acquired on a "may start" context that fail-fast and cancel both end; only the caller's context means `cancelled`. A worker that never got slots reports `not started` |
| Concurrent `stdout` node-runs race on mill's stdout | The engine wraps `Options.Out` in a locked writer |
| Failure wording | With fail-fast (the only mode, see C8) nothing new starts after a failure. Outputs are evaluated for every finished run; an output that reads a node that did not finish with items is `null` instead of an error |
| The vuln-sweep fix cannot work: skipping `triage` skips `write` | A separate `no-findings` node with the opposite `when` writes the fallback line |
| `when` refs left out of input inference, against spec §7.4 | They count like any reference. `when` may read `inputs`, `nodes`, `items` and `now`; `item` in `when` is a compile error. A `when` that fails or is not true or false fails the node (`M3101`), under its `on_error` |
| Bad `mode` or `on_error` used `M2101` (YAML parse error) | New code `M3201` invalid setting value, with its page and golden in the same commit |
| goleak is not a dependency | `go.uber.org/goleak` added (test-only, already on the allowlist) |
| Keys accepted before the engine honours them | The pipeline keys and the engine land in one commit |
| Node state under `on_error: continue` | One rule: the failed node-runs are recorded `failed`; the node counts as finished for its readers, with the items of the node-runs that succeeded; `nodes.x.state` is `failed` |
| Docs | C-5 also updates concurrency.md (no scheduler goroutine) and storage.md §3.1 |

| # | Decision | Answer |
|---|---|---|
| C8 | Cut `on_error: route` (and the `error` port) and `policy.fail_fast: false` | Cut to 1.x, agent's call (2026-11-13): no dogfood pipeline uses either. `on_error` is `fail` or `continue`; fail-fast is always on |
| C9 | `when` is per node, not per node-run | Yes; `filter` gates per item |
| C4 (revised) | `nodes.x.item` inside an `each` node-run | Lineage is built now: it is the item of `x` this node-run's item descends from (a walk of `meta.parents`), else `x`'s first item. A silent "always item 0" was the alternative |
| C10 | Event names | storage.md's, with two simplifications recorded there: no `NodeRunStateChanged` (created means queued, started means working) and no `RunStateChanged` |

### As built (2026-11-13)

- Commits: scheduler; event catalog and reducer; then pipeline keys, store and engine together (the keys do nothing without the engine).
- **Every engine test checks the invariants.** A test helper runs the engine, then asserts the scheduler is drained and that replaying `events.jsonl` through `fold` gives the state the actor ended with. goleak runs in the package's `TestMain`.
- **The actor's exit rule** is one line: it reads its inbox until no worker is out. A worker sends its one report without watching a context. User cancel and fail-fast both end one "work" context that workers acquire slots and run parts on; the actor tells them apart by whether the caller's context ended.
- **Failed `when`** is recorded as a node-run that was created and finished `failed` without starting, so the log shows which node broke the run.
- **Outputs** are evaluated for every run. In a done run an output that reads a node with no items is `null`; in a run that did not finish, any output that cannot be evaluated is `null`.
- **Not built, as planned:** `on_error: route`, `policy.fail_fast: false` (C8). Keys for later slices are still `M3001`.
- **Spec patches proposed, not applied** (they need the user): §7.3 `when`: "if false, the node is skipped" (per node, not per node-run; `item` is not readable); §15.8: outputs that read a node with no items are `null`; §7.3 `on_error`: `route` arrives after 1.0.
- **M0 finding closed:** `nightly-vuln-sweep-lite` no longer calls the agent on zero findings (a `when` on the agent step, a `no-findings` step with the opposite `when`). Checked with a real run: scan, skip, report, no agent call.

### Task C-1: node keys in the pipeline

- [x] **Files:** `internal/pipeline/{parse,compile,spec}.go`, tests.
- [x] Node keys: `mode` (`batch` default, `each`), `concurrency` (integer ≥ 1, only with `mode: each`), `when` (one expression), `on_error` (`fail` default, `continue`, `route`), `needs` (list of node ids: order edges only, checked like `in`). Top level: `policy: { fail_fast: bool }` (default true; any other policy key is `M3001`).
- [x] `Node` gains `Mode`, `Concurrency`, `When *expr.Template`, `OnError`; `Ports` gains `error` when `on_error: route`; `Graph` gains `FailFast`. References inside `when` are order edges and are checked like any expression. `when` does not take part in primary-upstream inference.
- [x] **Tests (first):** `TestParse_NodeKeys` (each key, each bad value with its line), `TestCompile_WhenRefsOrder`, `TestCompile_NeedsOrderOnly`, `TestCompile_ErrorPort` (`in: x.error` compiles only with `on_error: route`).
- [x] **Commit** `feat(pipeline): mode, concurrency, when, on_error, needs, fail_fast`.

### Task C-2: event catalog and reducer

- [x] **Files:** create `internal/core/event/event.go`, `internal/core/fold/fold.go`, tests; modify `internal/store/rundir.go` (`Append(event.Event)` replaces `Event(typ, nr, data)`), `internal/archtest/layers.txt` if needed.
- [x] **Interfaces produced:**
  ```go
  // event
  type Event struct{ Seq int64; TS time.Time; Type Type; NR string; Data any } // Data is one of the structs below
  type RunCreated struct{ LogV int; Run core.RunID; Pipeline, BundleHash string; Local bool }
  type NodeRunStarted struct{ Node, Part string; Index int }                   // Index: the each item, -1 for batch
  type NodeRunFinished struct{ State core.State; Reason string; ExitCode int; DurationMS int64; ItemsOut map[string]int; Error *errs.Object }
  type RunFinished struct{ State core.State; Reason string; DurationMS int64; Error *errs.Object }
  func Encode(e Event) ([]byte, error); func Decode(line []byte) (Event, error) // unknown type: kept as raw, never an error
  // fold
  type Run struct{ ID core.RunID; Pipeline string; State core.State; Reason string; Nodes map[string]*NodeRun; Seq int64 }
  type NodeRun struct{ Node string; Index int; State core.State; Reason string; ExitCode int; ItemsOut map[string]int }
  func Apply(r Run, e event.Event) (Run, error) // pure; an illegal transition is an error
  func Replay(lines iter.Seq[[]byte]) (Run, error)
  ```
  The wire shape of the four existing events does not change (same JSON keys as slice B), except `NodeRunStarted.index` and the `error` objects, which are new.
- [x] **Tests (first):** `TestEncodeDecode_RoundTrip`, `TestDecode_UnknownTypeKept`, golden event lines; `TestApply_Transitions` (table of legal and illegal), `TestApply_Pure` (same input twice, equal output; input not mutated), `FuzzReplay` (never panics).
- [x] **Commit** `feat(core): typed event catalog and the fold reducer`.

### Task C-3: scheduler

- [x] **Files:** create `internal/engine/sched/sched.go`, tests.
- [x] **Interfaces produced:**
  ```go
  type Pool struct{ Name string; Size int }  // Size is set by the first request that names the pool
  type Request struct{ Order int; Pools []Pool }  // Order: topological index, lower first
  func New() *Scheduler
  func (s *Scheduler) Acquire(ctx context.Context, r Request) (release func(), err error)
  func (s *Scheduler) AssertDrained() error      // every grant released, nobody waiting
  ```
  A request is granted only when every pool it names has a free slot, all taken at once. Waiters are served in `(Order, arrival)` order; a waiter that cannot be served does not block a later one that can. `release` is idempotent. A cancelled `ctx` returns its error and holds nothing.
- [x] **Tests (first):** `TestAcquire_AllOrNothing`, `TestAcquire_OrderedWaiters`, `TestAcquire_CancelWhileWaiting`, `TestRelease_Idempotent`, `TestAssertDrained`, a race test with 200 goroutines over three pools asserting no pool ever exceeds its size.
- [x] **Commit** `feat(sched): slot pools with atomic multi-pool grants`.

### Task C-4: run actor and workers

- [x] **Files:** rewrite `internal/engine/engine.go` into `engine.go` (API, options), `actor.go` (the loop, readiness, failure policy), `worker.go` (one node-run), `items.go` (meta, lineage, storing); tests.
- [x] **The loop.** State: per node `pending | running | done | failed | skipped`, the finished nodes' items, the live node-runs. On start and after every worker report: for each pending node whose `After` and `In` nodes are all terminal, in topological order, decide (engine.md §4): closed inputs → skipped (slice B's rule); upstream failed with `on_error: fail` → not started; `when` false → `skipped(when_false)`; else expand (batch: one node-run; each: one per input item, zero items → done with no node-runs) and start workers. The run ends when nothing is live and nothing can start.
- [x] **Workers.** Acquire slots (C3), evaluate `with` against the snapshot the actor gave them (`item` is the node-run's own item in `each`), drive the session, report `{nr, outcome}`. A panic in a worker is recovered and reported as `M0001`.
- [x] **Failure policy** (§15.8) as review focus 5. The run's error is the first failure with `on_error: fail`, in event order. Cancel (`ctx`) wins over everything: live node-runs end `cancelled`, the run ends `cancelled`.
- [x] **`each` results.** A node is done when all its node-runs are terminal. Items per port are concatenated in input order; item ids are `<node>[<i>]@1/<port>/<n>`; parents are that node-run's one input. With `on_error: continue` or `route` a failed node-run does not fail the node.
- [x] **Progress lines** stay one per node, written by the actor when the node finishes: `✓ triage ×3 3 items 4.2s` for `each`.
- [x] **Tests (first):** the review-focus tests; `TestParallel_IndependentNodesOverlap` (two nodes, each waits for the other to have started); `TestWhen_FalseSkips`, `TestWhen_NotBoolFails`; `TestEach_ZeroItems`; `TestEach_ItemVar`; every slice A and B engine test and testscript still passes unchanged (except node-run ids for `each`).
- [x] **Commit** `feat(engine): run actor, parallel node-runs, each, when, on_error`.

### Task C-5: examples, docs

- [x] `examples/each-fanout.mill.yaml` (a list, `mode: each` over it with `concurrency`, a `when` gate) in `examples.txtar`; fix `nightly-vuln-sweep-lite` with `when: ${{ size(nodes.scan.items) > 0 }}` on the agent step and a fallback report line (the M0 finding: one paid call to write "No findings.").
- [x] `CHANGELOG.md`, `docs/agents/HANDOFF.md`, `engine.md` (C1, C2 as built), this file's checkboxes.
- [x] **Commit** `docs: M1 slice C state`.
- [ ] Push, PR, independent code review (needs the user's go-ahead to push).

## Slice D: reliability

**Goal:** a run that nobody watches protects itself: a step that fails for a passing reason is tried again, a step that hangs is stopped, and a run that burns too many tokens or too much time is ended with a clear error and exit code 9.

**Architecture:** `engine/retry` (L4) is pure: it parses a retry policy and answers "retry this failure, and after how long". `engine/budget` (L4) is a pure ledger: usage in, "which limit is hit" out. The run actor (slice C) uses both: a failed node-run that the policy matches is followed by a new attempt (`<node>@2`) after a timer on the injected clock; each node-run has a deadline; usage reported by parts is folded into the ledger. `pipeline` (L2) learns `retry`, `timeout` and `budget`. `core/event` gains `RetryScheduled`, `Usage`, `BudgetExceeded`.

**Spec:** [§7.3](../../spec/07-pipeline-format.md), [§15.3, §15.5, §15.6](../../spec/15-execution.md), [§17.2](../../spec/17-cli.md#172-exit-codes), [§29.6](../../spec/29-errors.md); [engine.md](engine.md) §4, §6, §7, §9. **Start condition:** slice C (`feat/M1c-engine`); branch `feat/M1d-reliability` stacks on it.

**Not in slice D (moved, see D1–D3):** store group commit, the item commit protocol, `run.lock` (M2, with the daemon that needs them); `store/cas` (M3, with the first part that makes an artifact); `redact` and the secrets broker (M3, with the keychain backend and the first part that takes a secret). Also not here: `cancel_grace` as a setting (`proc` already sends SIGTERM, waits 5 s, then SIGKILL; it becomes a setting in slice E); workspace reset on retry (M3, with workspaces); `max_agents` (the `agents` pool caps it; a per-run pool comes with the daemon); `budget.max_cost_usd` (needs model prices from the agent registry: slice E); `defaults.retry`.

### Review focus

1. **Terminal states stay final** (engine.md §4). A retry is a new node-run: `build@1` ends `failed` and stays failed; `build@2` is created, waits, runs. Replay equals live for a run with retries. Tests: `TestRetry_NewAttemptPerTry`, the `runEngine` replay check.
2. **Only safe retries by default** (spec §15.3). With no `retry` key: 2 retries on `transient` and `rate_limited`, and only when the part is idempotent or the failure says retryable. A failed `sh` (class `user`) is not retried. `retry: {max: 0}` turns it off. Tests: `TestRetry_DefaultPolicyTable`.
3. **Time is the injected clock.** Backoff waits, node timeouts and `max_wall` use `clock.Clock`; tests use the fake clock and never sleep. `rate_limited` with `retry_after` waits at least that long. Tests: `TestRetry_BackoffOnFakeClock`, `TestRetry_HonoursRetryAfter`, `TestTimeout_FailsNodeRun`.
4. **A timeout is a failure of the node, a budget stop is a cancel of the run.** Timeout: the node-run ends `failed`, class `timeout`, `M4201`, and may be retried or continued past like any failure. Budget: live node-runs end `cancelled` with reason `budget`, the run ends `cancelled` with reason `budget`, error `M4101` (tokens), `M4102` (wall) or `M4107` (nodes), and `mill run` exits 9. Tests: `TestTimeout_IsAFailure`, `TestBudget_Table`, `run_budget.txtar`.
5. **Cancel during a backoff wait** ends the run at once: the waiting attempt ends `cancelled`, no timer or goroutine is left (goleak). Test: `TestCancel_DuringBackoff`.
6. **Retries count against `max_nodes`**, and an `each` node retries only the node-runs that failed. Tests: `TestRetry_EachRetriesOnlyFailed`, `TestBudget_MaxNodesCountsAttempts`.

### Decisions

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| D1 | Store group commit, item commit protocol, `run.lock` | Move to M2: they exist for crash recovery and for two processes on one store, and nothing before the daemon needs either | Build now as milestones.md lists | default, agent's call (2026-11-13) |
| D2 | `store/cas` | Move to M3 (first artifact: `git.diff`) | Build now | default |
| D3 | `redact` and the `env` secrets backend | Move to M3 with the keychain backend, `secrets:` and the node `env` key. No M1 part takes a secret; agent CLIs sign in through their own files under `HOME` | Build now | default |
| D4 | Backoff grammar | `exp(2s, x2, max 5m)`, `linear(2s, +2s, max 1m)`, `fixed(10s)`, as engine.md §7 | Only `exp` | default |
| D5 | Jitter | Delay is uniformly random in [0.5d, d], from a seed derived from the run id and node-run id, so a fake-clock test can compute it | No jitter | default |
| D6 | Timeout defaults | 30 m for a node-run, 2 h for an agent node-run (engine.md §12); `timeout: 0` is not allowed | No default | default |
| D7 | Budget keys in D | `budget: {max_tokens, max_wall, max_nodes}`; `--budget-tokens` on `mill run` overrides `max_tokens` (accepts `500k`, `2m`) | All five keys | default |
| D8 | Where usage comes from | `Emitter.Usage` (the contract has it); the `agent` part starts reporting the usage it already parses. The actor writes a `Usage` event per report and folds it | Parse in the engine | default |

### Independent review (2026-11-13): changes to the tasks below

A separate agent reviewed slice D while the two pure packages were being built. **Where a task below disagrees with this section, this section wins.**

| Finding | Change |
|---|---|
| Layering: `pipeline` (L2) cannot import `engine/*` | The packages are `internal/core/retry` and `internal/core/budget` (L1, pure), built and committed (`73bd56f`). There is no `core/policy`. `core/budget` never creates an M-code; the engine maps a `budget.Hit` to one |
| `run_budget.txtar` cannot work: the step environment drops `ECHO_AGENT_TOKENS`, and the `echo` agent is `stdout-text`, so its usage is always zero | The `echo` registry entry becomes `stdout-json`: the test binary prints `{"result":"echo: <prompt>","usage":{"input_tokens":<bytes of stdin>,"output_tokens":<bytes of result>}}`, with `ResultPath`, `UsageIn`, `UsageOut` set. The result text is unchanged |
| No usage reaches the engine: the agent part drops it and `outcome` has no usage | The agent part calls `c.Out.Usage(u)`. `outcome` carries the collector's summed usage. On a node-run's report the actor appends `Usage` (when non-zero), then `NodeRunFinished`, then checks the budget. A token hit is final even when no work is left: a one-agent pipeline over budget ends `cancelled`, reason `budget`, exit 9 |
| Retry state in `fold` was not specified | New `core.StateRetrying`. `RetryScheduled{attempt, of, retry_at, delay_ms, reason}` moves a queued node-run with attempt ≥ 2 to `retrying`. `NodeRunStarted` accepts `queued` or `retrying`. `NodeRunFinished` accepts `queued`, `retrying` or `working` (a cancel during backoff). `of` is `Max + 1` |
| A waiter goroutine plus a "retry due" report is extra machinery | The new attempt's worker waits first: `select` on the clock and on the work context, then acquires slots. No slots are held while waiting; live counting and the single report are unchanged; a cancel during the wait reports `not started` |
| "Each index's last attempt" conflicts with code that loops over every run | A retry replaces `ns.runs[i]` in place with the new attempt's `runState`. The retry is scheduled in `finished()` before the `ns.live == 0` check, and only when the run is not stopping. `Attempt` is carried on `runState` (no more hard-coded 1) |
| A timeout would be recorded as `M0001` | The node-run's context is `context.WithCancelCause(a.work)`; the timeout timer calls `cancel(errNodeTimeout)`. Classify in this order: a `Done` wins; then cause `errNodeTimeout` gives `failed`, `M4201`, class `timeout` (the part's own `Fail` is replaced, its exit code kept); then a cancelled work context gives `cancelled`. The deadline starts after the start ack, not while waiting for slots |
| The fake clock has no sync point; a goroutine per timeout | `clock.Clock` gains `AfterFunc(d, f) (stop func() bool)` (Real: `time.AfterFunc`; Fake: fires on `Advance`), and `Fake` gains `BlockUntil(n)` (returns when n timers or waiters are pending). Timeouts use `AfterFunc` |
| One stop reason | `fail(err)` becomes `stop(reason, err)`, first one wins. It decides a cancelled node-run's reason (`cancelled`, `fail_fast`, `budget`) and the run's: `RunFinished{state: cancelled, reason: budget, error: M4101}` |
| CLI | `local.Result` gains `Reason`; `mill run` prints the error and returns 9 for `cancelled` with reason `budget`; the `--json` record gains `reason`. A bad `--budget-tokens` value is `M1305` (the spec's "an argument isn't one of its values"), registered with page and golden; the flag joins the usage line and the did-you-mean list |
| Budget totals kept twice | Tokens live in `fold.Run` (`TokensIn`, `TokensOut`, from `Usage` events). The actor checks with `budget.New(limits).AddUsage(total).Exceeded(0)` |
| An explicit `retry` with no `on` | It uses the default matchers (`class:transient`, `class:rate_limited`) and, being explicit, skips the idempotent-or-retryable rule |
| Docs | D-5 also updates layers.md (the `engine/retry`, `engine/budget` rows) and milestones.md (the `retry-rate-limit` example and the redaction test move with slice E and M3) |

| # | Decision | Answer |
|---|---|---|
| D9 | Cut `max_nodes` (`M4107`) and `max_wall` (`M4102`) | Cut to 1.x, agent's call (2026-11-13): loops are out of 1.0 and node timeouts already bound each step. `budget:` has one key, `max_tokens`. The ledger package keeps the code for all three |
| D10 | A waiting attempt's state | `retrying`, as spec §15.3 and engine.md §4 |
| D11 | What a token budget stops | Everything live is cancelled (engine.md §6); spec §15.5's "no new agent node-runs" wording is a proposed patch |
| D4 (kept) | `linear`, `fixed` and `code:` | Kept: they are already built and tested in `core/retry` |

### As built (2026-11-13)

- **Built by subagents, checked by the main session.** Five builders (retry package, budget package, events and reducer, clock and pipeline keys and usage plumbing, engine and CLI integration), each briefed with the files it may touch and told not to commit. The main session ran the gate on each, read the engine diff, and committed. A sixth agent reviewed the engine diff before it was committed.
- **Code review findings, fixed before the commit:** (1) a caller's cancel arriving while a budget stop wound the run down turned it into a plain cancel (exit 1, log and result disagreeing); a recorded budget stop now stays one. (2) A part's own failure recorded just before the timeout timer fired was replaced by `M4201`; only a part the timer stopped times out now. (3) The timeout testscript is skipped without `pgrep`. Each has a test.
- **Retry order in an `each` node is not fixed:** a waiting attempt holds no slot, so a sibling node-run may run before it. Output order is still input order.
- **`Usage` is written once per node-run**, when it reports, with the sum of what the part reported. Parts that report as they go (a streaming agent) come with slice E.
- **The Ctrl-C testscript no longer sleeps:** it waits for a marker file the node writes. The fixed wait had flaked twice under the race detector.
- **Spec patches proposed, not applied:** §15.5 a token budget cancels everything live (not only "no new agent node-runs"); §7.3 `retry.on` also takes `code:`; §7.2 `budget` has only `max_tokens` in 1.0.

### Task D-1: `engine/retry`

- [x] **Files:** `internal/core/retry/retry.go`, `retry_test.go` (built by a subagent, checked and committed by the main session).
- [x] **Interfaces produced:**
  ```go
  type Policy struct{ Max int; Backoff Backoff; On []Matcher; Default bool } // Default: the built-in policy, which also needs idempotent-or-retryable
  type Backoff struct{ Kind string; Initial, Step, Cap time.Duration; Factor float64 } // Kind: exp | linear | fixed
  type Matcher struct{ Kind, Value string }                                           // exit:N | class:C | code:Mxxxx
  type Failure struct{ Class errs.Class; Code string; ExitCode int; Retryable bool; RetryAfter time.Duration }
  func ParseBackoff(s string) (Backoff, error)
  func ParseMatcher(s string) (Matcher, error)
  func DefaultPolicy() Policy                      // max 2, exp(2s, x2, max 5m), class:transient, class:rate_limited
  func (p Policy) Match(f Failure, idempotent bool) bool
  func (b Backoff) Delay(attempt int) time.Duration // attempt 1 = the first retry; no jitter
  func Jitter(d time.Duration, seed string) time.Duration // uniform in [d/2, d], deterministic in seed
  func (p Policy) Next(f Failure, idempotent bool, failedAttempt int, seed string) (delay time.Duration, ok bool) // false when no match or attempts are used up; max(jittered backoff, f.RetryAfter)
  ```
  Errors from the parsers are plain `error`s with the offending text; `pipeline` wraps them as `M3201`.
- [x] **Tests (first):** table tests for both parsers (valid forms, whitespace, bad units, negative and zero values, unknown kinds); `Delay` for each kind including the cap; `Match` for each matcher kind and the default policy's idempotent-or-retryable rule; `Next` attempts accounting (`Max: 2` allows attempts 2 and 3, not 4); jitter bounds over 1000 seeds and determinism; `FuzzParseBackoff`, `FuzzParseMatcher` (never panic).
- [x] **Commit** `feat(retry): retry policies, backoff grammar, matchers`.

### Task D-2: `engine/budget`

- [x] **Files:** `internal/core/budget/budget.go`, `budget_test.go` (built by a subagent, checked and committed by the main session).
- [x] **Interfaces produced:**
  ```go
  type Limits struct{ MaxTokens int64; MaxWall time.Duration; MaxNodes int } // zero = no limit
  type Ledger struct{ … }                                                   // value type; methods return a new Ledger (pure, like fold)
  func New(l Limits) Ledger
  func (l Ledger) AddUsage(u core.Usage) Ledger   // tokens = in + out
  func (l Ledger) AddNodeRun() Ledger             // one per node-run created, attempts included
  func (l Ledger) Tokens() int64; func (l Ledger) NodeRuns() int
  func (l Ledger) Exceeded(wall time.Duration) (limit string, used, max int64, ok bool) // limit: max_tokens | max_wall | max_nodes; first hit in that order
  func (l Ledger) Remaining(wall time.Duration) (tokens int64, wallLeft time.Duration)  // -1 / 0 for no limit
  func ParseCount(s string) (int64, error)        // "500k", "2m", "1500", "1_000_000"
  ```
- [x] **Tests (first):** each limit alone and together, the at-limit boundary (used == max is not exceeded; used > max is, except `max_nodes` where creating the node-run that would be number max+1 is refused), purity, `ParseCount` table and fuzz.
- [x] **Commit** `feat(budget): run ledger and limits`.

### Task D-3: pipeline keys

- [x] **Files:** `internal/pipeline/{parse,compile,spec}.go`, tests.
- [x] Node keys `retry: {max, backoff, on}` (`on` is a list of matcher strings) and `timeout` (a Go duration string, > 0). Top level `budget: {max_tokens, max_wall, max_nodes}` (`max_tokens` and `max_nodes` are whole numbers, also as `2_000_000` or `"500k"`; `max_wall` a duration). `Node` gains `Retry retry.Policy` (the default policy when the key is absent), `Timeout time.Duration` (the default by part kind); `Graph` gains `Budget budget.Limits`. Every bad value is `M3201` at the value's position.
- [x] `pipeline` (L2) cannot import `engine/*` (L4): the policy and limits types the compiler fills live where L2 may see them. Move `Policy`, `Backoff`, `Matcher` and `Limits` type definitions and their parsers into `internal/core/policy` (L1), with `engine/retry` and `engine/budget` holding the behaviour. (If the reviewer finds a simpler split, take it.)
- [x] **Tests (first):** `TestParse_Retry`, `TestParse_Timeout`, `TestParse_Budget` (good and bad values with lines), defaults.
- [x] **Commit** with D-4.

### Task D-4: the actor retries, times out and enforces budgets

- [x] **Files:** `internal/engine/{actor,worker}.go`, `internal/core/event`, `internal/core/fold`, `internal/parts/builtin/agent`, `internal/surface/cli/{run.go,local/local.go}`, `internal/errs` (codes, pages, goldens), tests.
- [x] **Events:** `RetryScheduled{attempt, of, retry_at, delay_ms, reason}` on the new node-run's id (written right after its `NodeRunCreated`); `Usage{tokens_in, tokens_out, model}` on the node-run; `BudgetExceeded{limit, used, max}` run-level. `fold.NodeRun` gains `Attempt`-aware state and `fold.Run` gains `Tokens`.
- [x] **Retry.** When a node-run ends `failed` and `policy.Next` says retry: the node is not complete; the actor creates `<nr base>@<n+1>`, writes `RetryScheduled`, and starts a waiter goroutine that sleeps on the clock (or the work context) and then reports `retry due`; the actor then starts the attempt's worker like any node-run. A node's result uses each index's last attempt. Fail-fast applies only when no retry is scheduled.
- [x] **Timeout.** The worker runs the part on a context with the node's deadline, built on the injected clock (a clock timer that cancels, not `context.WithTimeout`, so the fake clock drives it). On expiry the outcome is `failed` with `M4201` class `timeout`, not `cancelled`.
- [x] **Budget.** The actor keeps a `budget.Ledger`: `AddNodeRun` before creating any node-run (a refusal ends the run with `M4107`), `AddUsage` on every `Usage` report, and a wall timer for `max_wall`. On a hit: `BudgetExceeded`, stop with reason `budget` (live node-runs `cancelled`, reason `budget`), run `cancelled` with reason `budget` and the error. `Options.BudgetTokens` (from `--budget-tokens`) overrides the pipeline's `max_tokens`.
- [x] **CLI.** `--budget-tokens <n>`; a run that ends `cancelled` with reason `budget` exits 9 (§17.2); the `--json` run record carries `reason`.
- [x] **Codes** (each with page and golden in this commit): `M4101` token budget exceeded (`budget`), `M4102` time budget exceeded (`budget`), `M4107` node budget exceeded (`budget`), `M4201` node timed out (`timeout`).
- [x] **Tests (first):** the review-focus tests; `run_budget.txtar` (echo agent with `ECHO_AGENT_TOKENS`, `--budget-tokens 10`, exit 9, `M4101` on stderr, `"reason":"budget"` in `--json`); `run_retry.txtar` (a script that fails twice with `ok_codes` and `retry: {max: 2, on: [exit:7], backoff: fixed(10ms)}` then passes).
- [x] **Commit** `feat(engine): retries, node timeouts, run budgets`.

### Task D-5: docs

- [x] An example `examples/retry-and-budget.mill.yaml` in `examples.txtar`; `CHANGELOG.md`, `docs/agents/HANDOFF.md`, `milestones.md` (D1–D3 moves), `engine.md` §6–7 as built, this file's checkboxes.
- [x] **Commit** `docs: M1 slice D state`.
- [ ] Push, PR (needs the user's go-ahead to push).
