# M1: Engine core, local mode

Status: in progress (slice A built 2026-11-13, awaiting PR review; slice B built 2026-11-13 on `feat/M1b-parts`, awaiting PR review; slice C built 2026-11-13 on `feat/M1c-engine`, awaiting PR review; slice D built 2026-11-13 on `feat/M1d-reliability`, awaiting PR review; slice E planned and reviewed 2026-12-06 on `feat/M1e-agents`, awaiting the user's answers to E1 and E14). Date: 2026-11-13.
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
| **E** Agents and config | Agent registry in Go, `codex`, usage, error normalization (T3), structured output; Lua `init.lua`, settings registry, `config get --why` (trimmed by E1–E8: Lua, structured output, `config get` and `codex` leave the slice) | 1.5 d (about 1 d after E1–E8) | `feat/M1e-agents` |
| **F** CLI and exit | `--local`, `--each`, `--dry-run`, `mill lint`, `mill runs --store`; example suite; `morning-brief-lite`; `mlog` and the `metrics` registry; M1 fitness functions and coverage floors (trimmed by F2–F11: `--each`, `--dry-run`, `mill runs`, `--verbose`, `mlog`, `metrics` and benchmarks leave the slice) | 1 d (about 5.1 d of work, 3.1 d of wall time, after F1–F17 and the plan review; mostly gate work) | `feat/M1g-cli` |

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
| Bad `mode` or `on_error` used `M2101` (YAML parse error) | New code `M3201` invalid setting value, with its page and golden in the same commit (renumbered `M3004` on 2026-12-07: `M3201` is the budget check, spec §7.8) |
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
- **Spec patches applied** (user, 2026-12-06; proposed here 2026-11-13): §7.3 `when`: "if false, the node is skipped" (per node, not per node-run; `item` is not readable); §15.8: outputs that read a node with no items are `null`; §7.3 `on_error`: `route` arrives after 1.0.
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
| D11 | What a token budget stops | Everything live is cancelled (engine.md §6); spec §15.5's "no new agent node-runs" wording is a proposed patch; applied (user, 2026-12-06) |
| D4 (kept) | `linear`, `fixed` and `code:` | Kept: they are already built and tested in `core/retry` |

### As built (2026-11-13)

- **Built by subagents, checked by the main session.** Five builders (retry package, budget package, events and reducer, clock and pipeline keys and usage plumbing, engine and CLI integration), each briefed with the files it may touch and told not to commit. The main session ran the gate on each, read the engine diff, and committed. A sixth agent reviewed the engine diff before it was committed.
- **Code review findings, fixed before the commit:** (1) a caller's cancel arriving while a budget stop wound the run down turned it into a plain cancel (exit 1, log and result disagreeing); a recorded budget stop now stays one. (2) A part's own failure recorded just before the timeout timer fired was replaced by `M4201`; only a part the timer stopped times out now. (3) The timeout testscript is skipped without `pgrep`. Each has a test.
- **Retry order in an `each` node is not fixed:** a waiting attempt holds no slot, so a sibling node-run may run before it. Output order is still input order.
- **`Usage` is written once per node-run**, when it reports, with the sum of what the part reported. Parts that report as they go (a streaming agent) come with slice E.
- **The Ctrl-C testscript no longer sleeps:** it waits for a marker file the node writes. The fixed wait had flaked twice under the race detector.
- **Spec patches applied** (user, 2026-12-06; proposed here 2026-11-13): §15.5 a token budget cancels everything live (not only "no new agent node-runs"); §7.3 `retry.on` also takes `code:`; §7.2 `budget` has only `max_tokens` in 1.0.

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

## Slice E: agents and settings

Status: built 2026-12-06 (E-0..E-5, F1, F2; see "As built"). The independent plan review (2026-12-06, 21 findings) is folded in below. User answered E1, E8, E14 (accepted) and E15 (accepted).

**Goal:** when claude is rate-limited or its provider is briefly down, mill tries the call again with nobody watching, and an expired login fails with a message that says what to run. Slice D built the retry machinery. Its default policy matches only `transient` and `rate_limited` (D-1, `core/retry` `DefaultPolicy`), and today every agent failure is `M6300` class `agent` (`internal/parts/builtin/agent/agent.go:122`, `internal/agents/output.go:47`), so the policy never fires for an agent. A failed agent call is retried only when its registry entry cannot change anything (`ReadOnly`, R-B1). In M1 that is claude limited to read-only tools (E13) and the echo test agent. If the user declines E14, claude's failures get their classes but are not retried. Slice E also makes the two scheduler pool sizes settings.

**Architecture:** L5 and L7 only. `engine`, `core` and `partproto` do not change.

- `agents` (L5) gets error rules on `Entry` and one translator, `agents.Normalize` (translation point T3 in [errors.md](errors.md) §3). It reads only text that carries an error: the result of a claude `is_error` document and the stderr tail. It never reads the transcript, because item data in the prompt can contain "429" or "rate limit" (R-B2). It returns an `*errs.Error` with a class, a code, `Retryable` and `RetryAfter`. Those fields already reach the engine: `partproto.FailureOf` keeps them (`internal/partproto/part.go:152`), `parthost` keeps a registered code (`internal/parthost/guard.go:117`), and the actor builds its `retry.Failure` from them (`internal/engine/actor.go:613`).
- `Entry` gets `ReadOnly`, set only where the CLI's own arguments enforce it. The claude entry runs with `--tools Read,Grep,Glob --strict-mcp-config` (E13). A model name the entry does not list is passed through after validation, as one argv element (E6).
- `config` (L5, new) is the settings registry: a Go table with id, default, range, help and env var, resolved from built-in defaults and `MILL_*` variables (spec §19.2 layers 1 and 5). `internal/config 5` is already in `internal/archtest/layers.txt`, and `.golangci.yml:164` already lets this package read the environment. It holds `max_concurrent_nodes` and `max_concurrent_agents`. `surface/cli/local` resolves them once per run and builds the scheduler from them.
- The echo agent (`internal/testutil/echoagent`) learns `@echo:rate-limit` and `@echo:fail` from [testing.md](testing.md) §3, so a pipeline in `examples/` can show a rate limit being retried.

**Spec:** [§11.1](../../spec/11-agents.md#111-agent-registry-millagent-in-lua), [§15.3](../../spec/15-execution.md), [§19.2, §19.6](../../spec/19-config-lua.md#192-load-order-and-precedence), [§29.4, §29.6, §29.7](../../spec/29-errors.md#297-agent-errors-are-normalized); [errors.md](errors.md) §3 T3, §5; [configuration.md](configuration.md) §2, §4; [testing.md](testing.md) §3. **Start condition:** slice D (`feat/M1d-reliability`); branch `feat/M1e-agents` stacks on it.

**Not in slice E (see E1–E8):** Lua (`init.lua`, `settings.lua`, `.mill/mill.lua`, `mill.setup`, `mill.agent`, gopher-lua, `M8001`, `M8004`), cut to 1.x; `mill config get --why` (M5-lite, with the rest of `mill config`); structured output (`MILL_OUTPUT`, the node `output` schema, validation and retry-once, `agent.extract`, `M6301`), moved to M3; `budget.max_cost_usd` and model prices, cut to 1.x; usage reported while an agent runs, moved to M3; `cancel_grace` as a setting, cut to 1.x; `codex` and the `stdout-jsonl` output kind, cut to 1.x. Also not here: Gemini, Aider, OpenCode and Ollama entries (1.x); terminal mode, `auto_answer` and `M6304` (M6, not in 1.0); per-agent pools and circuit breakers (M4, D36); the `effort`, `env`, `detect` and `trust_prompt` registry fields; rules keyed on exit codes (spec §29.7's `exit = 130`; no built-in entry needs one, and the engine already records a cancel); `MILL_WORKSPACE` and `MILL_ARTIFACTS` (M3); `env.passthrough`, so an agent that signs in with an API key variable can run from cron (M3, with the secrets broker and the node `env` key, R-m10); redaction of agent output quoted in an error's cause (M3, with `redact`, as slice D's D3 decided; the stderr tail is quoted today).

### Review focus

1. **Only a read-only agent is retried.** With no `retry` key, a rate-limited or transient failure is retried when the entry is `ReadOnly`, and never otherwise. The agent part is not idempotent, so the default policy fires only because `Normalize` sets `Retryable`. An unknown failure (`M6300`, class `agent`) is never retried. Tests: `TestNormalize_NotReadOnlyNeverRetryable`, `TestAgent_RateLimitIsRetryable`, `run_rate_limit.txtar`; slice D's `TestRetry_DefaultPolicyTable` unchanged.
2. **Item data cannot steer a retry.** `Normalize` sees the `is_error` result and stderr, never stdout's transcript, so a failure whose transcript quotes "429 rate limit" stays `M6300`. Tests: `TestNormalize_Table` negative fixtures, `TestAgent_TranscriptTextNotMatched`.
3. **No limit holds a run for long.** A plan usage limit is `M6204`, class `rate_limited`, never retryable. A `retry_after` over the default backoff cap (5 min, `retry.DefaultPolicy().Backoff.Cap`) gives `Retryable` false and `RetryAfter` 0, with the reset time in the help. So an explicit `retry: {on: [class:rate_limited]}` waits at most its backoff, never hours. Tests: `TestNormalize_UsageLimitNotRetryable`, `TestNormalize_RetryAfterCapped`, `TestNormalize_ExplicitPolicyWaitsAtMostBackoff` (through `retry.Policy.Next` with a non-default policy).
4. **Vendor text never becomes a headline** (spec §29.1 rules 5 and 7). The headline is mill's own words with the agent id. The matched line, cut to 200 bytes, goes in the cause. Test: `TestNormalize_HeadlineIsOurs` (every fixture: under 100 characters, lowercase start, and no fixture substring of 12 bytes or more in the headline).
5. **Rules are data, and the data is checked.** Every built-in rule has a `(?i)` pattern, a known class and a registered code, and the error it builds has `rule.Class` (`Normalize` always calls `WithClass`). The first match wins, so specific rules come first. Tests: `TestRules_Valid`, `TestNormalize_FirstRuleWins`, `FuzzNormalize` (never panics, never returns nil, and `0 <= RetryAfter <= cap` whenever `Retryable`).
6. **A failed call's tokens count.** Usage from stdout is reported before the failure, whether the agent exited 0 with `is_error` or exited non-zero. The actor already writes `Usage` before `NodeRunFinished` for a failed node-run (`internal/engine/actor.go:565`). Test: `TestAgent_FailureReportsUsage`, run with the fake exiting 0 and exiting 1.
7. **Settings fail loudly.** A bad `MILL_MAX_CONCURRENT_AGENTS` stops `mill run` before anything runs, names the variable and exits 5. An empty value counts as unset. An unknown `MILL_*` name close to a setting's (`MILL_MAX_CONCURENT_AGENTS`) prints one warning with the right name. Tests: `TestSettings_BadValue`, `TestSettings_EmptyIsUnset`, `TestSettings_NearMissWarns`, `TestLocal_MaxNodesFromEnv`.

### Decisions

The agent decided every row; each is open to the user's veto. E1 and E14 need the user's answer. E1–E5 and E7 settle the items earlier slices left to slice E (see "Owed by earlier slices").

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| E1 | Lua config (`init.lua`, `mill.setup`, `mill.agent`, `settings.lua`, project `.mill/mill.lua`) | **Cut to 1.x** by the 1.0 rule ([../headless-1.0.md](../headless-1.0.md) §2). None of the three dogfood pipelines reads config, and the two settings 1.0 needs come from `MILL_*` variables (spec §19.2 layer 5), which a crontab line or a launchd plist can set. With E6 a new model needs no config. The settings registry is where Lua plugs in later. Without Lua a user cannot fix a stale error rule, add an agent or widen the step environment (that moves to M3, R-m10). This reverses "kept on purpose: Lua config" in headless-1.0 §2 | Move to M2, where `milld` loads and reloads config (about 1 day there, plus gopher-lua and its sandbox); build now as the slice table said (about 1 day) | user, 2026-12-06: accepted. **Amended the same day** by the owner's Mermaid answers ([mermaid.md](mermaid.md) §4.0, Q1 (c)): M1 stays Lua-free; Lua comes back for node spec files in milestone MM (data-only sandbox, `internal/luaapi`) and for config in M2, where `milld` loads and reloads it (headless-1.0 D6) |
| E2 | Structured output (`MILL_OUTPUT`, node `output:` schema, validate, retry once, `agent.extract`, `M6301`) | **Move to M3.** The first pipeline that reads a typed agent result is `issue-to-pr` (its `plan` node, spec §7.5), built in M3. Until then the agent part turns a JSON object or array reply into a JSON item (`toItem`, `agent.go:140`) | Build now (about 0.5 day): `MILL_OUTPUT` and a prompt suffix, a JSON Schema check (a new dependency), one retry | agent's call, open to veto |
| E3 | `budget.max_cost_usd` and model prices | **Cut to 1.x.** `max_tokens` already stops a runaway run. Prices change by vendor and month, and a cost budget with a stale price table looks safe when it is not. `core.Usage.CostMicroUSD` stays, unused | Read claude's own `total_cost_usd`; a `price` per model in the registry | agent's call, open to veto |
| E4 | Usage reported while an agent runs | **Move to M3**, with `agent.loop`, the first node that makes many calls in one node-run. A headless `claude -p` call reports usage once, at the end, so streaming changes nothing for M1 pipelines. The budget is still checked after every node-run (`actor.go:574-576`) | Switch claude to `--output-format stream-json` now and send `Usage` to the actor mid-run (a new worker-to-actor message) | agent's call, open to veto |
| E5 | `cancel_grace` as a setting | **Cut to 1.x.** `proc` keeps its fixed 5 s between SIGTERM and SIGKILL (`internal/proc/proc_unix.go:15`). No pipeline needs another value, and spec §19.6 has no such setting | A `cancel_grace` setting, passed to every part constructor that calls `proc.Start` (`sh`, `exec`, `check`, `agent`) | agent's call, open to veto |
| E6 | A model name the entry does not list | **Passed through, validated.** A name in `Models` adds its alias args (`haiku`). Any other name must match `^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,99}$` and goes into argv as one element, `--model=<name>`, so it cannot become a flag. A name within edit distance 2 of an alias fails in `Build` with a did-you-mean (`hiaku` → `haiku`). An entry with no `ModelFlag` (echo) keeps today's closed list | Keep the closed list for every entry (a mill release per new model, since E1 cuts Lua); pass through unvalidated (the first plan; argv injection, R-M2) | **changed by review (R-M2)**, open to the user's veto |
| E7 | Settings in M1 | `config` package with a Go registry, defaults and `MILL_*` variables; two settings, `max_concurrent_nodes` (16, 1–256) and `max_concurrent_agents` (4, 1–64). The defaults are spec §19.6's; the ranges are this plan's own, with no source. `mill config get --why` moves to M5-lite, which keeps `mill config` ([../headless-1.0.md](../headless-1.0.md) §2) | Also `mill config get --why` now (about 0.2 day) | agent's call, open to veto |
| E8 | `codex` in 1.0 | **Cut to 1.x**, with the `stdout-jsonl` output kind. No dogfood pipeline names codex; the "fallback when claude is rate-limited" needs a person to pass `--input agent=codex`; and its JSONL shape has no recorded output (R-M3). For 1.x: `codex exec --json --skip-git-repo-check --sandbox read-only --color never`, prompt on stdin, flags checked against `codex exec --help` 0.167.1 | Keep, as the first plan did, and write it into headless-1.0 §2 as an explicit exception; needs recorded fixtures first | user, 2026-12-06: accepted |
| E9 | `codex` headless arguments | Moot while E8 cuts codex; the flags are kept in E8's row for 1.x | | moot |
| E10 | Which agent failures are retryable | `Retryable = rule.Retryable && entry.ReadOnly`. Rules mark `rate_limited` and `transient` retryable; `auth`, `agent` and the usage limit (`M6204`) are not; a `retry_after` over the 5 min backoff cap is not. A non-read-only entry is never retried on a guess (spec §15.3, AGENTS.md). The first plan's premise, "M1 agents are read-only", was false: `claude -p` runs with the user's permission settings (`builtin.go:13`) | Mark nothing retryable and let pipelines opt in with `retry: {on: [class:rate_limited]}` | **changed by review (R-B1, R-M5, R-m3)**, open to the user's veto |
| E11 | New codes | `M6201` agent rate limited (`rate_limited`) and `M6202` agent not signed in (`auth`), as spec §29.4 lists them; **new** `M6203` agent provider unavailable (`transient`), **new** `M6204` agent usage limit reached (`rate_limited`), **new** `M8002` invalid config setting value (`user`). `M3201` cannot be reused for a setting: the `M3` range is L2 only (`errscheck` `allowed`). The `M8` area is renamed from "Lua config" to "Config" (`internal/errs/codes.go:100`) | One code per class, all new | default; **changed by review (R-M5, R-m9)**; spec patch proposed |
| E12 | Echo agent state for `@echo:rate-limit` | Per node, not per item: `MILL_NODE_ID` is the node id (`internal/engine/worker.go:94`). The echo agent creates `$TMPDIR/mill-echo-<MILL_RUN_ID>-<MILL_NODE_ID>.<k>` with `O_CREATE|O_EXCL` for k = 1..n and fails while one of them is new, which is atomic without locks, so `each` node-runs cannot race. testing.md's `$MILL_SCRATCH` does not exist until M3 | A read-increment-write counter (races under `mode: each`); a state path in the directive | default; **changed by review (R-m11)** |
| E13 | How claude is made read-only | The claude entry's headless args gain `--tools Read,Grep,Glob --strict-mcp-config` (both in `claude --help`, Claude Code 2.1.332): only built-in tools that read, and no MCP servers from the user's or project config. Triage keeps the ability to read the repo. `ReadOnly: true` is set only after E-0 records the tool list of a real call with these flags | `--tools ""` (no tools at all; triage then sees only the prompt); leave claude's tools as they are and never retry claude in M1 | **added by review (R-B1)**, open to the user's veto |
| E14 | Recorded agent output (errors.md §5: "agent rule tables per built-in registry entry, with recorded outputs") | E-0 records claude's real output before E-1 is built. Runs that cannot authenticate cost nothing and the builder makes them. One paid call (a few hundred tokens, the user's account) records a success and the tool list for E13; the user says yes or no once, when approving this plan, so no build step waits on a person. Rate-limit and overload texts cannot be produced on demand: those fixtures stay synthetic and say so in their file names. If the answer is no, claude's `ReadOnly` stays false (E10) | Synthetic fixtures only (the first plan; it contradicts errors.md §5 and tests the parser against a guess) | user, 2026-12-06: accepted |
| E15 | Settings files, hooks and plugins on each claude call (open doubt 1) | The claude entry's headless args gain `--restricted` after `--strict-mcp-config`. `claude --help` (2.1.332) says it ignores user, project and local settings files, so the user's hooks and plugins no longer run on each call or retry, and it confines the file tools to the working directories | Leave hooks running (a retry runs them again) | user, 2026-12-06: accepted |

### Independent review (2026-12-06): changes to the tasks below

A separate agent reviewed the plan before any code. **Where a task below disagrees with this table, this table wins.** Every finding is accepted; R-m6 no longer applies once codex is cut.

| Finding | Verdict | Change |
|---|---|---|
| B1 (blocker): claude is not read-only; `claude -p` uses the user's permission settings, so retrying it re-runs a step that may have written files | accepted | `Entry.ReadOnly`; `Retryable = rule.Retryable && ReadOnly`; claude gets read-only tools (E13) and `ReadOnly` only after E-0 proves the tool list (E14). Test `TestNormalize_NotReadOnlyNeverRetryable` |
| B2 (blocker): `Normalize` matched the transcript, so item data could reclassify a failure and cause a retry | accepted | `Normalize(e, what, errText)` sees only the `is_error` result and the stderr tail. Negative fixtures and `TestAgent_TranscriptTextNotMatched`. errors.md T3 updated in E-5 |
| M1: a failed call's usage was dropped on both paths | accepted | `ParseOutput` returns usage with its error; new `agents.FailureInfo` reads usage and the error text on a non-zero exit. The usage test runs with exit 0 and exit 1 |
| M2: model pass-through allowed argv injection and lost the typo check | accepted | E6 changed: validated name, `--model=<name>` as one element, did-you-mean for near aliases |
| M3: synthetic fixtures contradict errors.md §5; codex's shape is unverified | accepted | New task E-0 records real output (E14) |
| M4: codex fails the 1.0 rule | accepted | E8 changed: codex and `stdout-jsonl` cut to 1.x. E-2 shrinks to model pass-through and claude's flags |
| M5: an explicit `retry:` could wait hours on a long `retry_after`; the usage limit shared `M6201` | accepted | Over the cap: `Retryable` false and `RetryAfter` 0, reset time in the help (`errs.Error` has no note field). New `M6204`. Test through `retry.Policy.Next` with an explicit policy. Spec §29.6 patch proposed |
| M6: `TestAgentClaudeIsError` breaks unlisted; E-1 and E-4 both edit the `errs` files | accepted | E-3 lists that test as changed. E-4's `errs` edits land after E-1's commit |
| m1: `retry_after` ignored units and could overflow | accepted | The pattern requires a seconds unit and at most 6 digits; the value is clamped before it is multiplied |
| m2: some patterns were too broad or missed current wording | accepted | Tightened patterns in E-1, each with a negative fixture, all `(?i)` |
| m3: the 15 min cap was a new number | accepted | The cap is the default backoff's `Cap`, 5 min |
| m4: "failed: exit 0" headline; signal text lost | accepted | `Normalize` takes the `what` string (`exit 3`, `killed by signal (…)`) or reports `agent %q reported an error` |
| m5: a rule with no code fell to `M6300`'s class | accepted | `Normalize` always calls `WithClass(rule.Class)`; `TestRules_Valid` checks the built error's class |
| m6: `UsageCache` was dead and codex would count cache twice | accepted, moot | Codex is cut (E8); `UsageCache` is dropped |
| m7: `TestLocal_MaxNodesFromEnv` could not fail | accepted | `sleep 0.3` between `start` and `end` (it forces no order; it only makes overlap visible without the cap). Check once that the test fails with the variable unset |
| m8: settings validation thinner than the spec | accepted | Near-miss warning for unknown `MILL_*` names, known non-settings skipped; an empty value is unset; `" 4"` and `+4` rejected |
| m9: `M8002`'s title equalled `M3201`'s; the area is called "Lua config" | accepted | `M8002` "invalid config setting value"; area renamed "Config" (E11) |
| m10: nothing in 1.0 widens the step environment | accepted | Named as M3 work (secrets broker, node `env` key) in "Not in" and in the proposed headless-1.0 edit |
| m11: the echo counter raced under `each` | accepted | `O_EXCL` files, per node (E12) |
| N1: the headline check conflicted with the agent id | accepted | No fixture substring of 12 bytes or more in the headline |
| N2: guard citation off by one | accepted | `guard.go:117` |
| Doubt 10: the `M1c` lines in `exceptions.txt` are past their slice, and `until` is not checked | accepted | E-5 re-dates the three lines to the slice that removes each, or marks them `-` with a reason, and HANDOFF notes that `until` is advisory |

### Owed by earlier slices

Each item slices C and D left to slice E, and where it went.

| Item | Left at | Now |
|---|---|---|
| Pool sizes as settings | this file, C3 (line 337) | Task E-4 (E7) |
| `cancel_grace` as a setting | this file, slice D "Not in" (line 453) | Cut, E5 |
| `budget.max_cost_usd` (needs model prices) | this file, slice D "Not in" (line 453) | Cut, E3 |
| Usage reported as the agent goes | this file, slice D "As built" (line 509) | Moved to M3, E4 |
| The `retry-rate-limit` example | [milestones.md](milestones.md) lines 82 and 94; this file, slice D review table (line 495) | Task E-5 |
| Agent failures in the classes the default retry matches | [HANDOFF.md](../../agents/HANDOFF.md) line 43 | Tasks E-0 to E-3 |

### Proposed edits outside this plan (not applied; the docs task applies the ones the user accepts)

- [../headless-1.0.md](../headless-1.0.md) §2, row M1, "Kept on purpose": drop "Lua config", add "settings from `MILL_*` variables" (if E1 stands). Row M3: add "`env.passthrough` through the secrets broker and the node `env` key" (R-m10).
- [milestones.md](milestones.md) § M1: the Agents and Config bullets follow E1–E4, E7 and E8; the L5 package list reads `config` instead of `config config/settings`.
- [configuration.md](configuration.md) §1–2: the registry is in `internal/config`, not `config/settings`.
- [errors.md](errors.md) §3 T3: the input is the agent's error text (the `is_error` result, then up to 32 KiB of stderr), not "the last 64 KiB of output".
- Spec §29.4: `M6xxx` row adds `M6203` agent provider unavailable and `M6204` agent usage limit reached, and `M6202` reads "not signed in" instead of "auth expired"; `M8xxx` row adds `M8002` invalid config setting value, and the area is named "Config". Spec §29.6: `rate_limited` is retried by default only for a read-only agent and only when the reset is near. Spec §11.1: `models` lists aliases, and any other valid name passes through (E6). Spec §19.6: `MILL_*` variables are the only settings source in 1.0 (if E1 stands).

### Task E-0: record claude's real output

- [x] **Files:** `internal/agents/testdata/recorded/claude-<version>-*.json` and `*.txt`, plus a `README.md` there with the command behind each file. Session ids, account ids and email addresses are replaced with placeholders before anything is saved.
- [ ] **Free runs (the builder makes them):** `claude -p --output-format json` with every E13 flag, in a temp `HOME` with no credentials. Before running, the builder checks that the call cannot authenticate (no `ANTHROPIC_API_KEY` in the environment, no credentials store the CLI can reach); if it cannot be sure, the run counts as paid. They record the not-signed-in text, its exit code and whether `--model=<name>` and `--tools Read,Grep,Glob` parse.
- [x] **Paid run (only if the user answered yes to E14):** one call with the E13 flags and `--output-format stream-json --verbose`, prompt "reply with ok". It records a success document and the `system` init line, whose tool list must be exactly `Read`, `Grep`, `Glob` with no MCP servers. Only then does E-2 set `ReadOnly: true` on claude.
- [x] Rate-limit, overload and usage-limit texts cannot be produced on demand. Their fixtures are written by hand and named `synthetic-*.txt`.
- [ ] **Commit** with E-1.

### Task E-1: error rules and `agents.Normalize` (T3)

- [x] **Files:** `internal/agents/{entry,builtin,normalize,output}.go`, `normalize_test.go`, `testdata/normalize/*.txt` (the E-0 recordings plus synthetic cases, including negative ones); `internal/errs/codes.go`, `samples_test.go`, `explain/M6201.md`, `M6202.md`, `M6203.md`, `M6204.md`, goldens (`go test ./internal/errs/ -update`).
- [x] **Interfaces produced:**
  ```go
  // Rule maps an agent's error text to a class (spec §29.7).
  type Rule struct {
      Match      *regexp.Regexp // compiled with (?i)
      Class      errs.Class
      Code       string         // "" = the class's code: rate_limited M6201, auth M6202, transient M6203, else M6300
      RetryAfter *regexp.Regexp // group 1: whole seconds, at most 6 digits
      Retryable  bool           // counts only when the entry is ReadOnly
      Help       string
  }
  // Entry gains: Errors []Rule; ReadOnly bool

  // Normalize turns a failed call into a coded error. what says how it ended
  // ("exit 3", "killed by signal (…)", or "" when the agent reported an error
  // with exit 0). errText is the agent's own error text: the is_error result,
  // then at most 32 KiB of stderr; never the transcript. It never returns nil.
  func Normalize(e Entry, what, errText string) *errs.Error

  // FailureInfo reads what a failed call left on stdout: its usage and, for
  // stdout-json, the ResultPath of an is_error document. It never fails.
  func FailureInfo(e Entry, stdout []byte) (usage core.Usage, errText string)
  ```
- [x] `Normalize` applies the first matching rule, calls `WithClass(rule.Class)`, and sets `Retryable = rule.Retryable && e.ReadOnly`. A `RetryAfter` over `retry.DefaultPolicy().Backoff.Cap` sets `Retryable` false and `RetryAfter` 0 and adds the help `the limit resets in <d>; rerun then, or use another agent`. The seconds are clamped before they are multiplied. No match: `M6300`, headline `agent %q failed: <what>`, or `agent %q reported an error` when `what` is empty, with the last stderr lines as the cause (today's text).
- [x] Headlines: `agent %q is rate limited`, `agent %q hit its usage limit`, `agent %q is not signed in`, `agent %q provider is unavailable`. The cause is the matched line, cut to 200 bytes on a rune boundary (`truncate`).
- [x] Starting rules, most specific first, each with at least one positive and one negative fixture (the patterns are checked against the E-0 recordings where one exists):

  | Entry | Match (all `(?i)`) | Class, code | Retryable | Help |
  |---|---|---|---|---|
  | `claude` | `usage limit\|\blimit\b.*\bresets?\b` | `rate_limited`, `M6204` | no | `the plan's usage limit resets later; rerun then, or use another agent` |
  | `claude` | `rate.?limit\|\b429\b\|too many requests`; retry_after `retry.after\D{0,3}(\d{1,6})\s*s(ec(ond)?s?)?\b` | `rate_limited`, `M6201` | yes | |
  | `claude` | `overloaded\|\b529\b\|API Error: 5\d\d\|(status\|http\|code)\W{0,3}5\d\d\b\|ECONNRESET\|ETIMEDOUT` | `transient`, `M6203` | yes | |
  | `claude` | `please run /login\|invalid api key\|not (logged\|signed) in\|oauth token (has )?expired` | `auth`, `M6202` | no | `run claude once by hand to sign in` |
  | `echo` | `429 rate limit`; retry_after `retry after (\d{1,6})s\b` | `rate_limited`, `M6201` | yes | |
  | `echo` | `not signed in` | `auth`, `M6202` | no | `sign in to echo` |

- [x] `ParseOutput` returns the usage it found even when it returns an error. Its `is_error` branch returns `Normalize(e, "", result)`. `stdout-json`'s "no result in stdout" cases stay `M6300`, because a broken parser is not a rate limit.
- [x] **Tests (first):** `TestNormalize_Table` (each fixture gives code, class, retryable, retry_after; negative fixtures give `M6300`), `TestNormalize_FirstRuleWins`, `TestNormalize_NoMatchIsM6300` (with `what` and with an empty `what`), `TestNormalize_NotReadOnlyNeverRetryable`, `TestNormalize_UsageLimitNotRetryable`, `TestNormalize_RetryAfterCapped`, `TestNormalize_ExplicitPolicyWaitsAtMostBackoff`, `TestNormalize_HeadlineIsOurs`, `TestRules_Valid` (every built-in entry; the built error's class is `rule.Class`), `TestFailureInfo` (usage and error text from an `is_error` document; nothing from garbage), `TestParseClaudeIsError` updated (an `is_error` rate-limit result is `M6201`, with usage), `FuzzNormalize`.
- [ ] **Commit** `feat(agents): normalize agent failures into error classes`.

### Task E-2: model pass-through; claude's read-only flags

- [x] **Files:** `internal/agents/{entry,build,builtin}.go`, `agents_test.go`.
- [x] `Entry` gains `ModelFlag string` (`claude`: `--model`; `echo`: none). `Build`: a model in `Models` adds its args; a name within edit distance 2 of an alias (`errs.Nearest`) is an error with a did-you-mean; any other name must match `^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,99}$` and is added as the single element `--model=<name>`; an entry with no `ModelFlag` keeps today's "no model %q (known: …)" error. The agent part already wraps a `Build` error as `M5201`.
- [x] The claude entry's `HeadlessArgs` become `-p --output-format json --tools Read,Grep,Glob --strict-mcp-config` (E13). `ReadOnly: true` on claude only after E-0's paid run proves the tool list; on echo always.
- [x] **Tests (first):** `TestBuildClaude` updated (argv includes the E13 flags), `TestBuildModelPassThrough` (`claude-opus-5` gives `--model=claude-opus-5`), `TestBuildModelPassThrough_RejectsFlag` (`--dangerously-skip-permissions`, `-c x=y`, an empty name, 101 characters: all errors), `TestBuildModelTypoSuggests` (`hiaku` suggests `haiku`), `TestBuildUnknownModel` changed to use `echo`, `TestBuildPromptNeverAFlag` unchanged.
- [ ] **Commit** `feat(agents): pass through valid model names; claude runs with read-only tools`.

### Task E-3: the agent part classifies failures; echo directives

- [x] **Files:** `internal/parts/builtin/agent/{agent,agent_test}.go`; `internal/testutil/echoagent/main.go`.
- [x] On a non-zero exit the part calls `agents.FailureInfo(entry, stdout)`, reports the usage with `c.Out.Usage`, and returns `agents.Normalize(entry, what, errText + "\n" + stderr tail)`, where `what` is today's `exit N` or `killed by signal (…)` text; `InNode` and the exit code are set as today. On exit 0, the usage `ParseOutput` returns is reported before its error is returned. "Cannot start" stays `M6300`; "not found on PATH" stays `M6101`.
- [x] Echo directives, read from the prompt: `@echo:rate-limit <n> <secs>` prints `429 rate limit, retry after <secs>s` to stderr and exits 1 for the first `n` calls of a node (E12), then answers as usual; `@echo:fail <exit> <text>` prints `<text>` to stderr and exits `<exit>`. `ECHO_AGENT_EXIT` and `ECHO_AGENT_JSON` stay for the existing tests.
- [x] **Tests (first):** `TestAgent_RateLimitIsRetryable` (`M6201`, class `rate_limited`, `Retryable`, `RetryAfter` 1 s), `TestAgent_NotSignedIn` (`@echo:fail 1 not signed in` gives `M6202`, not retryable), `TestAgent_FailureReportsUsage` (a fake `claude` script on PATH prints an `is_error` result with usage; run once exiting 0 and once exiting 1; the recorder has the usage both times), `TestAgent_TranscriptTextNotMatched` (a fake `claude` exits 1 with "429 rate limit" in a non-error stdout result and `boom` on stderr: `M6300`, not retryable), `TestAgentClaudeIsError` changed (expects `M6202`, and a headline without vendor text), `TestEcho_RateLimitEachNoRace` (two concurrent calls of one node with `@echo:rate-limit 1 1`: exactly one fails); `TestAgentFails` unchanged (`boom` matches no rule: `M6300`); `TestConformance` unchanged.
- [ ] **Commit** `feat(agent): classify agent failures so rate limits are retried`.

### Task E-4: settings registry; pool sizes from settings

- [x] **Files:** create `internal/config/settings.go`, `settings_test.go`; modify `internal/surface/cli/local/{local,local_test}.go`, `internal/surface/cli/main_test.go`, `internal/errs` (`M8002` line, sample, page and goldens; the `M8` area renamed "Config", with any explain-index golden that changes).
- [x] **Interfaces produced:**
  ```go
  package config

  type Setting struct {
      ID       string // "max_concurrent_agents"
      Env      string // "MILL_MAX_CONCURRENT_AGENTS"
      Default  int
      Min, Max int
      Help     string
  }
  type Values struct{ MaxNodes, MaxAgents int }
  func Registry() []Setting // in spec §19.6 order
  // Resolve reads settings from environ (KEY=value entries). A bad value is
  // M8002 naming the variable and the range; an empty value is unset. Each
  // warning is one line about an unknown MILL_* name close to a setting's.
  func Resolve(environ []string) (v Values, warnings []string, err error)
  func Load() (Values, []string, error) // Resolve(os.Environ())
  ```
  A value must be decimal digits only, so `" 4"` and `+4` are errors (`strconv.Atoi` alone accepts `+4`). Names that are not settings and never warn: `MILL_RUN_ID`, `MILL_NODE_ID`, `MILL_DATA_DIR`, `MILL_DEBUG`, `MILL_SOCKET`. Only integer settings exist, so there is no type switch.
- [x] `local.Run` calls `config.Load()` before compiling, writes each warning to the progress stream, and passes `Sched: sched.New(map[string]int{engine.PoolNodes: v.MaxNodes, engine.PoolAgents: v.MaxAgents})`. `engine.NewScheduler` and its default constants stay for the engine's own tests.
- [x] **Tests (first):** `TestSettings_Defaults` (16 and 4, spec §19.6), `TestSettings_EnvOverrides`, `TestSettings_BadValue` (`abc`, `0`, `65`, `" 4"`, `+4` give `M8002`, variable named, class `user`), `TestSettings_EmptyIsUnset`, `TestSettings_NearMissWarns` (`MILL_MAX_CONCURENT_AGENTS` warns with the right name; `MILL_RUN_ID` does not); `TestLocal_MaxNodesFromEnv` (`MILL_MAX_CONCURRENT_NODES=1`, two independent `sh` nodes that each append `start`, `sleep 0.3`, then append `end` to one file: the file reads `start end start end`; the builder checks once that it fails with the variable unset); `TestRun_BadSettingExits5` in `main_test.go`.
- [ ] **Commit** `feat(config): settings registry with MILL_ variables; pool sizes from settings`.

### Task E-5: the `retry-rate-limit` example, docs

- [x] **Tests (first):** the `retry-rate-limit` stanza in `examples.txtar` and `run_rate_limit.txtar`, both below, written before the example file.
- [x] `examples/retry-rate-limit.mill.yaml`: one `agent: echo` node, prompt `@echo:rate-limit 1 1 …`, and **no `retry` key**, so it shows the default policy. In `examples.txtar`: stderr has `↻` and `class:rate_limited`, exit 0. One retry keeps the script near 2 s on the real clock (`max(jittered exp(2s), 1s)`).
- [x] `run_rate_limit.txtar`: the same with `--json`; `events.jsonl` has `RetryScheduled` and two node-runs for the node.
- [x] `internal/errs/errscheck/exceptions.txt`: re-date the three `M1c` lines to the slice that removes each, or mark them `-` with a reason. HANDOFF notes that the `until` column is not checked.
- [ ] `CHANGELOG.md`, `docs/agents/HANDOFF.md`, this file's checkboxes and an "As built" section, and the proposed edits above that the user accepted.
- [ ] **Commit** `docs: M1 slice E state`.
- [ ] Push, PR (needs the user's go-ahead to push).

**Build order:** E-0 first (the free runs at once; the paid run when the user has answered E14). E-1 then E-2, one builder, since both are in `internal/agents`. E-4's `config` and `local` code can be built beside them, but its `errs` edits (`M8002`, the area rename, goldens) land after E-1's commit, because both tasks edit `codes.go`, `samples_test.go` and the goldens. E-3 needs E-1 and E-2. E-5 last. No task touches `internal/engine`, so the invariants `runEngine` checks cannot move.

### As built (2026-12-06)

Built in two worker sessions, E-0 to E-2 first (commit `1699116`), then E-3 to E-5 with F1 and F2. `make check` green. Nothing pushed.

- **E-0:** the free not-signed-in runs were skipped: a temp `HOME` could not be shown to block the macOS Keychain, so they would have counted as paid. The auth fixtures are synthetic. The one paid call ran (E14) and is saved, redacted, in `internal/agents/testdata/recorded/`.
- **E-1:** `TestNormalize_HeadlineIsOurs` ignores a shared 12-byte window that is part of mill's own headline wording ("not signed in", "usage limit"); the plan's rule failed on the plan's own headlines. An over-cap `retry_after` keeps `M6201`.
- **E-3:** the error text `Normalize` sees on a non-zero exit is the `is_error` result, then the last 32 KiB of stderr. The agent part reports usage before returning any failure, on both paths. The echo agent's `@echo:rate-limit` slot files live in `$TMPDIR`; unit tests give each call its own `TMPDIR`.
- **E-4:** `local.Run` resolves settings before it reads the pipeline file, so a bad setting stops even a run whose file is missing. The `M8002` headline starts with "setting" so it does not start with the variable name. Values over 9 digits are rejected before `strconv.Atoi`. `TestLocal_MaxNodesFromEnv` was seen failing with the variable unset (`start start end end`). Extra tests: `TestLocal_BadSettingStopsRun`, `TestLocal_SettingWarning`.
- **E-5:** the three `M1c` lines in `exceptions.txt` are now `-`, each with a reason: no planned slice moves them. `until` is advisory; the file header and HANDOFF say so. The two testscripts keep testscript's inherited `PATH` (it holds the `mill` test binary), so each puts a guard `claude` that exits 99 first on `PATH`.
- **F1 (E15):** claude's headless args end `--tools Read,Grep,Glob --strict-mcp-config --restricted`.
- **F2:** `Entry.UsageIn` is a list of dotted paths, summed. claude's input usage is `input_tokens + cache_creation_input_tokens + cache_read_input_tokens` (the recorded call: 2 + 14741 + 3223 = 17966); echo keeps its one path. `budget.max_tokens` now sees cached input, so a claude run reaches a token budget far sooner than before.
- **Agent tests and PATH:** every agent unit test sets `PATH` to its own fake or echo dir plus `/usr/bin:/bin`, never the inherited `PATH`, so the real claude (in `/opt/homebrew/bin`) cannot run.
- **Not done here:** the "Proposed edits outside this plan" to `milestones.md`, `configuration.md` and `errors.md` T3 (another session owns the spec and `headless-1.0.md` edits); `docs/agents/CONVENTIONS.md` still calls `M8` "Lua config"; `examples/README.md` has no `retry-rate-limit` entry.

### Open doubts (after the review)

1. Do `--tools Read,Grep,Glob --strict-mcp-config` remove every way claude can change something? The user's hooks still run on every call, so a retry runs them again. Plugins are not covered by `--strict-mcp-config` as far as `claude --help` says. E-0's init line shows the tools and MCP servers but not hooks.
2. `Read` lets claude read any file the user can, and its answer goes into the report. That is true today as well; slice E does not change it.
3. Both CLIs may retry 429 and 529 themselves before they exit (the reviewer's belief, not checked). If so, mill's retry after 2–4 s will rarely succeed, so the default retry is worth less than the goal suggests, but it is no riskier.

## Review fixes (2026-12-06)

An independent review of the M0 and slice A to C code found eight bugs. Fixed on `feat/M1f-review-fixes`, each with a test that failed first:

| # | Bug | Fix | Test |
|---|-----|-----|------|
| 1 | A background child kept stdout open; `Wait` returned `ErrWaitDelay` and the step failed "cannot start" | `proc.Start` SIGKILLs the process group after the main process exits; `ErrWaitDelay` (exit 0) is success | `TestStartSweepsGroupOnNormalExit` |
| 2 | Errors quoted step output (80 bytes of a non-JSON line), agent stderr (20 lines) and agent stdout (200 bytes); they reach `events.jsonl` and the terminal | No output in the message or cause; the help names `logs/<nr>.out.log` or `.err.log`. Kept: `Normalize`'s matched line (one line, at most 200 bytes) as the cause of a classified failure (slice E rule 4). Redaction is still M3 | `TestShNonJSONKeepsOutputOutOfError`, `TestAgent_OutputNotInError`, `TestNormalize_NoMatchIsM6300` |
| 3 | Node id `a/b` passed parse | Already fixed in slice B: `internal/pipeline/parse.go:244` (`M1210`) | `pipeline_test.go:693` |
| 4 | Unbounded stdout capture (`run: yes`) | `cmdio.Capture`, 64 MiB; a full capture stops the command and fails `M5201` (sh, exec, check, agent) | `TestShOutputCapped`, `TestAgent_OutputCapped` |
| 5 | Store OS errors rendered as `M0001` | `store.osErr`: `M2003` with the path in `where.file` | `TestOSErrorsAreM2003` |
| 6 | `stdout` part built `&errs.Error{}` | Already fixed in slice B (`15d6526`): `errs.New("M5201", …)` at `stdout.go:22,27,31` | — |
| 7 | `check` wrote one `bytes.Buffer` from two goroutines | `cmdio.Capture` is mutex-guarded | `TestCheck_StdoutStderrNoRace` (`-race`) |
| 8 | A cancel after the last node finished made the run `cancelled` | `finish` reports done (or failed) when every node ended and none was cancelled | `TestRunCancelAfterLastNodeIsDone` |

The `sh` shell-injection risk is listed in HANDOFF §0 "Known risks"; `exec` is the answer.

## Slice F: CLI and exit

Status: planned 2026-12-06 on `feat/M1g-cli` (stacked on slice E and the review fixes, `8115453`). Independent plan review 2026-12-06 (18 findings: 1 blocker, 8 major, 9 minor), folded in below; see "Independent review". Built 2026-12-06, not committed (see "As built" at the end of this section).

**Goal:** close M1. Every exit criterion in [milestones.md § M1](milestones.md#m1--engine-core-local-mode) either passes in `make check` or is cut by a recorded decision. The user-facing part is small: `mill run --local` (so the crontab lines written now keep their meaning when M2 makes the daemon the default), `mill lint` (check a pipeline before cron runs it, with a caret under the bad spot and the `M3030` warning), `morning-brief-lite` as the second dogfood pipeline, and the two examples the exit criteria name (`budget-stop`, `cancel`). The rest is gate work: the invariant tests M1 still owes, the coverage floors (D39), the M1 fitness functions, and the Windows build and unit-test job that headless D3 asks of CI.

**Architecture:** no new Go package and no engine change. L7 and L2 for the features, L0 for rendering and the Windows `proc` stub, tests, CI and the gate for the rest.

- `surface/cli` gets the `--local` flag on `run` and a `lint` command. `surface/cli` may not build a part registry (A3, closed surface), so `lint` calls `local.Lint` in `surface/cli/local`, the composition root that already parses and compiles for `Run`. `Run` and `Lint` share one `compile(file)` helper and one `registry(clk)` helper, so lint knows exactly the parts and ports a run would.
- `pipeline` (L2) gets `Unconnected(g *Graph) []*errs.Error`, which builds the `M3030` warnings. It has to live in L2: the `M3` code range is L2-only (`errscheck_test.go:25`). It reads ports from `Node.Ports` minus `"error"` (the part's `Manifest.Out`; `compile.go:56`) and walks the node templates itself, because `Compile` keeps no ref list (`expr/template.go:183`).
- `errs` (L0) gets `Where.Span`, a caret line under the source line, and `Warning(err) string`, the `warning[Mxxxx]` form of `Human`. `core.IO` gets `Warn(err)`.
- `proc` (L0) gets `proc_windows.go`, a stub whose `Start` returns a plain error that callers already wrap, so the module builds and vets for Windows (headless D3).
- The echo agent learns `@echo:spawn-child <secs> <pidfile>` ([testing.md](testing.md) §3, [concurrency.md](concurrency.md) line 114), so the Ctrl-C test kills a real grandchild of an agent node.
- The coverage floors are a test in package `archtest` (internal test, to reuse `layerOf`, `layering_test.go:313`) that reads a cover profile. `make check` swaps `test-race` for a `cover` target that runs the same race tests with `-coverpkg=./...` and a profile.

**Spec:** [§17.1, §17.2, §17.10, §17.12](../../spec/17-cli.md#1710-no-daemon---local); [§29.2](../../spec/29-errors.md) (caret, warnings, cause chains), §29.4 (`M3030`); [§7](../../spec/07-pipeline-format.md) line 47 (`discard`, not built); [§10](../../spec/10-builtin-parts.md) line 32 (`assert` `else`); [testing.md](testing.md) §3 (echo directives), §8 (invariants → tests); [layers.md](layers.md) §8.1 (A4, A7, A9, A11, A14); [open-decisions.md](open-decisions.md) D39 (floors); [../headless-1.0.md](../headless-1.0.md) §6 D3 (Windows in CI). **Start condition:** slice E committed and the review fixes (`8115453`) on the branch; branch `feat/M1g-cli`.

"Headless D3" below is [../headless-1.0.md](../headless-1.0.md) D3 (Windows). "Slice D D3" is this file's slice D decision that moved `redact` and the secrets broker to M3.

**Not in slice F (see F2–F17):** `mill run --each` (1.x); `mill run --dry-run`, `MILL_DRY_RUN` and the node `destructive` key (M3, with the first destructive parts); `mill runs [--store]` (M2, with the index and the other run commands); `--verbose` (1.x; `--json` already carries the whole cause chain); the `= did you mean` / `= help` gutter restyle of positioned errors (1.x); `mill lint --fix`, `--code`, `--node`, project discovery with no file argument, and more than one error per file (1.x or M5-lite); the `discard` key that silences `M3030` (1.x); `mlog` and `metrics` (M2, with `milld.log` and the `Stats` intent, their only readers); benchmarks B1–B8, B11, B16 (1.x); the slot chaos test for invariant 7 (M2); invariant 9 and the redaction half of invariant 5 (M3, slice D D3); `@echo:ignore-term`; fitness check A5 (M3, when `runner`, `workspace` or `secrets` exists); a working process runner on Windows (Windows tier 2, M11; F-8 only makes the module build and runs the unit tests that need no process). Also not here: `run.json` gaining the run's `reason` (M2, with the index that reads it).

### Review focus

1. **`--local` changes nothing.** `mill run x --local` and `mill run x` produce the same events, items, stdout and exit code in M1. Every `examples.txtar` stanza passes `--local`. Tests: `TestParseRun_Local`, `examples.txtar`.
2. **Lint and run agree.** For the codes lint can produce before a run exists (`M1201`, `M1308`, `M3001`, `M3010`, `M3011`, `M3012`, `M3013`), `mill lint` and `mill run` give the same code, position and exit code. Both go through `local.compile`. Lint loads no settings and takes no `--input`, so `M8002` and `M1303` are run-only. Test: `TestLint_SameErrorAsRun`.
3. **A warning never changes the exit code** unless `--strict` is given (spec §29.2). With `--json`, warnings are in the document, never on stderr. Tests: `TestLint_WarningExit0`, `TestLint_StrictWarningExit5`, `lint.txtar`.
4. **`M3030` has no false positives.** It looks only at the part's declared ports (`Node.Ports` minus `"error"`), and only at nodes with two or more of them; an unread `error` port never warns. `assert`'s `else` port counts only when the node sets `else: route` (spec §10: with `fail` or `drop`, nothing is sent there). A port is connected when some node reads it with `in: x.port`, with a plain `in: x` whose default covers it (`InRef` doc, `spec.go:142`), or when any `nodes.x` reference appears in a node's `with` or `when` or in `outputs`, because `nodes.x.items` holds every port's items (slice B's spec §8 edit). `needs:` alone connects nothing. Every file in `examples/` lints clean. Tests: `TestUnconnected_Table`, `TestLint_ExamplesClean`.
5. **The caret is under the right characters.** `Col` is 1-based in bytes (what `yaml.v3` reports); the caret line copies tabs from the source line and counts a multi-byte rune as one column, so `^` sits under the token in a terminal. Tests: `TestHuman_Caret`, `TestHuman_CaretTab`, `TestHuman_CaretMultibyte`, `TestHuman_CaretPastEnd`.
6. **Ctrl-C leaves no grandchild and never shows `failed`** (invariant 8). After the run returns, the agent's own child (`sleep`) is gone, and `events.jsonl` has no `NodeRunFinished` with `failed` and no second `NodeRunStarted` for the node after the cancel; the node's last `NodeRunFinished` is `cancelled`. Each test uses its own `sleep` length and reads the child's pid from its pid file, so parallel packages cannot see each other's child. Tests: `TestLocal_CancelNeverFailed`, `run_cancel.txtar`.
7. **The floors gate; they do not just report.** `make cover` fails when any package drops below its baseline, and the baseline file cannot hold a number below the package's layer floor (D39). Test: `TestCoverageFloors_Synthetic`.
8. **No test runs the real claude or the network.** `examples.txtar` puts the guard `claude` (exits 99) first on `PATH` at the top, before every stanza; `morning-brief-lite`'s stanza also passes `--input agent=echo` and `file://` feeds.
9. **Feed text cannot reach a shell.** In `morning-brief-lite` the feed URLs reach `curl` as argv (`exec`), and the summary reaches `append` only on stdin; no `${{ }}` of item data appears in any `run:`. Test: the injection stanza in F-5 (`! exists pwned`).
10. **The module builds and vets for Windows, and the unit tests that need no process pass there** (headless D3). Tests: `make vet-windows` in `make check`; the `windows` CI job.

### Decisions

The agent decided every row unless the Answer column names the user; each agent row is open to the user's veto. A **cut** applies the 1.0 rule ([../headless-1.0.md](../headless-1.0.md) §2: a feature is in only if a dogfood pipeline uses it or mill cannot be operated without it).

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| F1 | `--local` in M1 | **Accepted, no effect.** Every M1 run is in-process. The flag exists so the crontab lines and the CI recipe (spec §17.12) written now keep their meaning when M2 makes the daemon the default. Listed in usage and in `runFlagNames` | Require it (breaks every existing command line and testscript); leave it out until M2 (the crontab lines change twice) | agent's call, open to veto |
| F2 | `mill run --each` (one run per stdin item, spec §14) | **Cut to 1.x.** No dogfood pipeline reads stdin; all three run from cron. `mode: each` already fans out inside one run (`each-fanout`) | Build now (about 0.5 d: a loop over `local.Run`, JSONL records, an exit-code rule for mixed results) | agent's call, open to veto |
| F3 | `mill run --dry-run` | **Move to M3**, with `git.push`, `gh.pr` and the node `destructive` key, the first parts a dry run must hold back. A "skeleton" that stubs agents but runs every `sh` step for real (spec §17.10 runs `sh` unless `destructive: true`, a key that does not exist yet) would look safe and is not | The milestones "skeleton" now: agent nodes emit a stub item with `dry_run: true`, steps see `MILL_DRY_RUN=1` (about 0.5 d) | agent's call, open to veto |
| F4 | `mill lint` scope | **`mill lint <file>... [--json] [--strict]`.** Parse and compile each file with the run's own part registry; report the first error per file (what `Compile` returns today) and every `M3030` warning. No settings, no inputs. Exit: 0 when clean; else the exit code of the first failing file's error (5 for a lint error, 2 for a missing file); 5 for any warning with `--strict`. No file argument is `M1308` (no project discovery until pipelines have a home, M2) | Every error per file (the compiler collects instead of returning; about 1 d); `--fix` and `--code --node` (1.x, editor work) | agent's call, open to veto |
| F5 | Caret line (slice A deferred it here) | **Build.** `Where.Span` (bytes; 0 means 1) and a caret line under the source line for any error that has one, so `mill run` gets it too. Spans set where the compiler knows the token: unknown key, part, port, node, input, and `M3030` | Caret width always 1 (no `Span`) | agent's call, open to veto |
| F6 | `= did you mean` / `= help` gutter lines (slice A deferred them here) | **Cut to 1.x.** The suggestion and help already print, one line each; the restyle rewrites every positioned golden and adds no information | Restyle now (about 0.2 d plus golden churn) | agent's call, open to veto |
| F7 | `--verbose` full cause chain (slice A deferred it here) | **Cut to 1.x.** `--json` already carries the whole chain (`errs.ToObject` recurses with no cap), so a script, or a person reading a cron log run with `--json`, sees every level today. Human output keeps three levels and `… n more` | A `--verbose` flag on `run` and `lint` that lifts `maxCauses` (about 0.1 d) | agent's call, open to veto |
| F8 | `M3030` (slice B deferred it here) | **Build, lint only.** The rule in review focus 4: declared ports only (never `error`), nodes with two or more, `assert`'s `else` only with `else: route`. `mill run` does not warn (a cron log is the wrong place). No `discard` key: the only way to silence it is to read the port; `--strict` is opt-in, so an intentional drop costs one warning line | Also warn in `mill run`; add `discard` now (a parse key, a spec §7 key, more tests); warn on `assert`'s `else` always | agent's call, open to veto; **changed by review (R-M2)** |
| F9 | `mill runs [--store]` | **Move to M2**, where the index and `mill logs`, `mill rerun` arrive and `--store` is the no-daemon path of the same command. No M1 exit criterion needs it; a cron user reads the cron log and `runs/<id>/run.json`. Built once in M2, not twice | Build now from `runs/*/run.json` (about 0.5 d; M2 redoes it over the index) | agent's call, open to veto |
| F10 | `mlog` and `metrics` | **Move to M2.** Their readers are `milld.log`, `mill daemon logs` and the `Stats` intent ([observability.md](observability.md) §2, §5), none of which exist before the daemon. `--local` already records its run in `events.jsonl` and `logs/`. F-7 moves them from M1's L0 list in [milestones.md](milestones.md) | Build `mlog` (copy rex `rexlog`) and an empty `metrics` registry now (about 0.5 d, no reader) | agent's call, open to veto |
| F11 | Benchmarks B1–B8, B11, B16 (exit criterion 5) | **Cut to 1.x.** headless-1.0 §2 already cuts "benchmarks beyond the ones `make check` gates"; `make check` gates none, and an ungated baseline rots. Exit criterion 5 then reads "`make check` green with the M1 fitness functions" | One benchmark (`fold.Replay` of 10 000 events) recorded in `BASELINE.md`, not gated | agent's call, open to veto |
| F12 | Fitness functions (exit criterion 5) | **A4, A7, A9, A11, A14 in `archtest`; goleak in every `TestMain` that exists or is added (F-7); a diff of `.golangci.yml` against [layers.md](layers.md) §8.2–8.3 for packages that exist.** A5 waits for `runner`, `workspace` or `secrets` (M3): today it cannot fail. A9 checks non-test imports only, as A2 does, so test-only modules (`testscript`, `goleak`) need no `ext` line. A11 covers `internal/archtest/exceptions.txt` only (the `errscheck` file stays advisory, HANDOFF §0) and compares the number after `M` in `until` with `internal/version/milestone.txt` (one line, `M1`; a directory with no `.go` file) | All of A1–A14 now (A12, A13 need `cmd/milld` and `sdk/go`, which do not exist) | agent's call, open to veto; **changed by review (R-m1, R-m6)** |
| F13 | Coverage floors (D39) | **Per layer, as D39 says, plus a per-package baseline that never drops** (`internal/archtest/coverage.txt`, `package percent`, rewritten with `-update`). **Measured with `-coverpkg=./...`**, so a package is credited for the statements any package's tests run: `partproto/conformance` and `parts/builtin/internal/cmdio` are tested through their callers and show 0 % per package today. Every package still under its floor after that gets direct tests in F-2, not an exception (D39 forbids a baseline under its floor); known per-package today: `core` (L1) 85.7 % against 95, `store` (L3) 78.4 % against 85. Layer T, `cmd/*` and packages with no statements are skipped | Per-package profiles with direct tests for `conformance` and `cmdio` (more tests, same assurance); floors from measured numbers only (D39's rejected option a) | floors: user, ADR-054 (D39); the measurement rule: agent's call, open to veto; **changed by review (R-B1)** |
| F14 | Windows (headless D3: "build and unit-test in CI, not in exit criteria") | **Task F-8.** A `proc_windows.go` stub (`Start` returns a plain "not supported on windows" error, which `cmdio` and the parts already wrap as `M5201` or `M6300`, so no new code); `TestMainRunSIGTERM` (`main_test.go:236-262`, uses `syscall.Kill`) moves to `main_unix_test.go` with `//go:build unix`, as does F-4's cancel test; `GOOS=windows go vet ./...` (which compiles the tests) joins `make check`; a `windows-latest` CI job runs `go test` on every package that does not depend on `internal/proc` | Leave Windows out of slice F (the first plan; it overrode a user decision) | user, 2026-12-06 (headless D3); **changed by review (R-M1)** |
| F15 | `morning-brief-lite` shape | Inputs `feed_a`, `feed_b` (defaults `https://go.dev/blog/feed.atom`, `https://github.blog/feed/`), `agent` (`claude/haiku`), `notes` (`~/notes`). **Each feed is cut to its first 40 000 bytes** before the prompt, so the prompt is bounded whatever a feed holds: two feeds are at most 80 KB, about 27k tokens at 3 bytes per token for XML, plus claude's fixed input of about 18k (slice E F2) and a reply under 1k, about 46k per run. **`budget.max_tokens: 100k`**, about twice that. Fetch with `exec` running `sh -c` with a fixed script and the URLs as positional arguments (argv, so a URL is never shell syntax); each URL is fetched to a temp file with `curl -fsSL --max-time 30`, so a failed fetch fails the node, then cut with `head -c 40000`. The summary reaches `append` (`sh`) only on stdin. The feed text comes before the instruction in the prompt. The defaults are not measured: no network was used. The byte cut makes the run safe whatever their size; the builder measures them once only if the user approves a network call | Keep the newest N entries' title and link (needs an XML parser or `xmllint`); fetch with `sh` and `json()` quoting like the vuln sweep | agent's call, open to veto; **changed by review (R-M3, R-M4, R-M5)** |
| F16 | Example names in exit criterion 1 | **Add `budget-stop` and `cancel`** as example files; `retry-and-budget` stays. The behaviour is already tested inline (`run_budget.txtar`, `run_signal.txtar`); the examples make the criterion literally true and give users something to copy. `cancel`'s inputs have defaults (`secs: 317`, `pidfile: /tmp/mill-cancel.pid`) and a comment says it is the Ctrl-C test fixture | Point the criterion at `retry-and-budget` and the inline scripts (edit milestones.md instead) | agent's call, open to veto |
| F17 | Invariant tests and loose ends not in exit criterion 4's reach | **Cut or moved:** the slot chaos test for invariant 7 (kill parts at random points) moves to M2, with crash recovery; `AssertDrained` already runs after every engine test. `@echo:ignore-term` is cut to 1.x: `proc`'s SIGTERM-then-SIGKILL is covered by `TestCancelKillsGroup`, and the directive would add 5 s to every run of the test. Invariant 9 and the redaction half of invariant 5 stay in M3 (slice D D3). `run.json` gaining `reason` moves to M2, with the index that reads it | Build the chaos test now (about 0.5 d, flaky by nature without the M2 recovery path); add `ignore-term` beside `spawn-child` | agent's call, open to veto |

### Independent review (2026-12-06): changes to the tasks below

A separate agent reviewed the plan before any code (`slice-f-review.md`, 18 findings), with `GOOS=windows go build/vet ./...` and `go test -cover ./...` run. **Where a task below disagrees with this table, this table wins.** Every finding is accepted.

| Finding | Verdict | Change, and where |
|---|---|---|
| B1 (blocker): `core` (85.7 %, L1 95), `partproto/conformance` (0 %) and `cmdio` (0 %) are also under their floors; F-2 as written turns `make check` red | accepted | F13: measure with `-coverpkg=./...`; F-2 lists every package under its floor before writing `coverage.txt` and raises each with direct tests (`core` and `store` known). F-2 re-sized 0.5 d → 1 d |
| M1: Windows was deferred against the user's D3 | accepted | F14 rewritten; new task F-8 (stub, `//go:build unix` on the two `syscall.Kill` tests, `vet-windows` in `make check`, `windows-latest` job); review focus 10 |
| M2: `Node.Ports` always includes `error`, so every node "has two ports"; `assert` undecided; `Compile` keeps no refs | accepted | Review focus 4, F8, F-6: ports are `Node.Ports` minus `"error"`; `assert` `else` counts only with `else: route`; `Unconnected` walks `With`, `When` and `Output.Expr`. Table cases added |
| M3: the `append` step could take LLM output of untrusted feed text into a shell | accepted | Review focus 9, F15, F-5: summary only on stdin, URLs only as argv; injection stanza with `$(touch pwned)` and `"; touch pwned #`, `! exists pwned` |
| M4: feed size unbounded against the budget and the model context; `--max-filesize` would fail every night on a large feed | accepted | F15, F-5: `--max-filesize` dropped; each feed cut to 40 000 bytes; `max_tokens: 100k` derived and written down. Measuring the real feeds needs the user's approval for a network call (not done) |
| M5: the echo agent echoes 200 bytes, so the test could not see `feed_b` | accepted | F-5: the feed text comes before the instruction in the prompt, and each fixture is one line under 40 bytes. An `ECHO_AGENT_FULL` variable would not work: the step environment passes only an allowlist (`proc/env.go:14`) |
| M6: hidden file conflicts in the build order (`main_test.go`, `examples.txtar`, `cli_test.go`) | accepted | F-4's Files list `main_test.go`. Build order is two lanes: one builder owns every `surface/cli` test file, `examples/` and the testscripts (F-0, F-4, F-5, F-6, F-8); goleak moves from F-3 to F-7, after every other task |
| M7: `run_cancel.txtar` and `TestLocal_CancelNeverFailed` both start `sleep 317`; `pgrep` in one sees the other | accepted | `cancel.mill.yaml` takes `secs`; the Go test uses 318, the script 317; the script checks the pid from the pid file, not `pgrep` |
| M8: `COVER_OUT ?= $(TMPDIR)/…` is `/mill-cover.out` on a runner without `TMPDIR`, and shared between sessions | accepted | F-2: the recipe makes its profile with `mktemp` and removes it on every exit path |
| m1: 3 `TestMain`s, not 13; `testscript.Main` runs and exits itself | accepted | F-7 (goleak moved there) names the packages; `cli` wraps `m` in a `TestingM` whose `Run` calls `m.Run()` then `goleak.Find()` |
| m2: spec §29.2's caret art is inconsistent (`41:13`, carets at 19, `plann` at 23) | accepted | F-1: the golden is built from the source line (col 23, span 5); F-7 fixes the spec art |
| m3: "pre-run error fixtures of `run_errors.txtar`" does not exist; `M1303` and settings errors are run-only | accepted | Review focus 2, F4, F-6: explicit code list; lint skips settings and the input check |
| m4: the guard `claude` covers only the `retry-rate-limit` stanza | accepted | Review focus 8, F-5: the guard goes at the top of `examples.txtar` |
| m5: no event carries `working`; `kill(pid, 0)` succeeds on a zombie | accepted | Review focus 6, F-4: assert on `NodeRunStarted` / `NodeRunFinished`; poll `kill -0` until `ESRCH` with a deadline |
| m6: archtest drops `until`; labels like `M1c`, `M5-lite` have no order; two `exceptions.txt`; no `internal/version` | accepted | F12, F-3: store `until`, compare the number after `M`, `archtest` file only, `milestone.txt` in a directory with no `.go` file |
| m7: exit criterion 2 says `sh` curl; F15 uses `exec` | accepted | F-7's milestones edit rewords criterion 2 |
| m8: `cancel.mill.yaml` had no input defaults | accepted | F16, F-4: `secs: 317`, `pidfile: /tmp/mill-cancel.pid`, a comment that it is a test fixture |
| m9: "D3" named two decisions | accepted | This section writes "headless D3" and "slice D D3" |

### M1 exit criteria → checks

From [milestones.md](milestones.md) § M1, measured on `8115453`. Windows is not an exit criterion (headless D3); F-8 does the CI build and unit tests D3 asks for.

| # | Criterion | Before F | After F | Built (2026-12-06) |
|---|---|---|---|---|
| 1 | Example suite `hello`, `each-fanout`, `retry-rate-limit`, `budget-stop`, `cancel` passes on Linux and macOS with `--local` | `hello`, `each-fanout`, `retry-rate-limit` pass in `examples.txtar`, which CI runs on ubuntu and macos; no `--local` flag; no `budget-stop` or `cancel` example | F-0 (`--local` on every stanza); F-4 (`budget-stop` stanza; `run_cancel.txtar` runs `examples/cancel.mill.yaml`) | **passes** locally on macOS: `examples.txtar` (every stanza `--local`, incl. `budget-stop`), `run_cancel.txtar`; Linux on CI only |
| 1 (note) | Windows: CI build and unit tests only (headless D3) | `GOOS=windows go build ./...` fails at `cmdio.go:90`; no Windows job | F-8 | **passes** locally: `GOOS=windows go build/vet ./...`, `make vet-windows` in `make check`; the `windows` CI job is unproven until it runs |
| 2a | `nightly-vuln-sweep-lite` moves to `mill run --local` in the crontab | flag missing; crontab not installed (HANDOFF §0, waiting on the user) | F-0 (flag); F-7 (the crontab lines in `examples/README.md` and HANDOFF). Installing them is the user's step: the agent may not edit the crontab | flag **done**; crontab line in `examples/README.md` and HANDOFF; installing it is the user's step |
| 2b | `morning-brief-lite` joins it | missing | F-5 (example and stanzas); F-7 (its crontab line, and criterion 2 reworded `sh` → `exec`); same user step | example and stanzas **pass** (echo agent, `file://` feeds); crontab line written; installing it and the first real run are the user's step |
| 3a | `--local --budget-tokens 1k` exits 9 with `M4101` | done without `--local`: `TestMainRunBudgetExit` (`main_test.go:136`), `run_budget.txtar` | F-0: `TestMainRunBudgetExit_Local`; F-4: the `budget-stop` stanza and `TestMainRunBudgetStopExample` | **passes**: `TestMainRunBudgetExit_Local`, `TestMainRunBudgetStopExample`, `budget-stop` stanza |
| 3b | Ctrl-C leaves no child processes, checked with `@echo:spawn-child` | partial: `run_signal.txtar` kills an `sh` grandchild; no echo directive | F-4: `@echo:spawn-child`, `TestLocal_CancelNeverFailed`, `run_cancel.txtar` | **passes**: `TestEcho_SpawnChild`, `TestLocal_CancelNeverFailed`, `run_cancel.txtar` |
| 4a | Invariants 4–9 tests green ([testing.md](testing.md) §8) | 6: `TestApply_Illegal`, `TestApply_Pure`. 7: `AssertDrained` in `runEngine` (every engine test). 4, 5, 8: no named test. 9: no secrets before M3 | 4: F-7 `TestStore_EventsAppendOnly`. 5: F-7 `TestLogs_ByteFaithful` (the byte-faithful half; redaction is M3). 6, 7: done (the chaos test is cut to M2, F17). 8: F-4 `TestLocal_CancelNeverFailed`. 9: M3 (slice D D3) | **passes**: 4 `TestStore_EventsAppendOnly`, 5 `TestLogs_ByteFaithful`, 6, 7 as before, 8 `TestLocal_CancelNeverFailed`; 9 M3 |
| 4b | engine ≥ 85 %, `core/fold` ≥ 95 % | met (engine 90.1 %, fold 98.9 %), not enforced | F-2: the L4 (85 %) and L1 (95 %) floors fail `make check` | **gated**: `make cover` (engine 90 %, fold 98 % in `coverage.txt`) |
| 5a | Benchmarks recorded as baselines | none exist | cut, F11 | cut (F11) |
| 5b | `make check` green with the M1 fitness functions | A1, A2, A3, A6, A8, A10, depguard, forbidigo, `errors-check`; goleak in `engine` only; no coverage target | F-2 (floors), F-3 (A4, A7, A9, A11, A14, lint-rule diff), F-7 (goleak in every `TestMain`); A5 to M3 (F12) | **passes**: `make check` green with floors, A4, A7, A9, A11, A14, depguard additions, goleak in 8 packages |

### Task F-0: `mill run --local`

- [x] **Files:** `internal/surface/cli/{run.go,main_test.go}`; `internal/surface/cli/testdata/script/examples.txtar`.
- [x] `--local` sets `runFlags.local` and changes nothing else (F1). Add it to `runFlagNames` and `runUsage`.
- [x] **Tests (first):** `TestParseRun_Local` (`--local` anywhere in argv parses; `--lokal` suggests `--local`), `TestMainRunBudgetExit_Local` (`run p.mill.yaml --local --budget-tokens 1k` exits 9 and stderr has `M4101`); every `exec mill run` line in `examples.txtar` gains `--local`.
- [ ] **Commit** `feat(cli): accept --local on mill run`.

### Task F-1: caret line and warnings in `errs`

- [x] **Files:** `internal/errs/{errs,render,render_test}.go`, goldens (`go test ./internal/errs/ -update`); `internal/surface/cli/core/{core,core_test}.go`; `internal/pipeline/{compile,parse}.go` (spans where the token is known) and their tests.
- [x] **Interfaces produced:**
  ```go
  // errs
  type Where struct { /* … */ Span int `json:"span,omitempty"` } // bytes from Col; 0 = 1
  func (e *Error) WithSpan(n int) *Error
  // Warning renders err like Human, headed warning[Mxxxx] (spec §29.2).
  func Warning(err error) string

  // surface/cli/core
  func (o IO) Warn(err error) // Warning(err) to Err; never decides an exit code
  ```
- [x] The caret line goes under the source line `writePosition` already prints: the gutter, then the source line's prefix up to `Col` with every non-tab rune replaced by one space, then `^` once per rune of the span, cut at the end of the line. No label after the carets (the headline is two lines above).
- [x] Spans: `M3001` (the key), `M3010` (the part id), `M3011` (the port), `M3012` and `M3013` (the name, from `refOffset`), `M3030` (the node id). Every other code keeps span 0, one caret.
- [x] **Tests (first):** `TestHuman_Caret` (golden built from spec §29.2's source line `      show: ${{ nodes.plann.item.plan }}`: `M3012` at col 23, span 5, carets under `plann`; the spec's own header and caret columns disagree, R-m2), `TestHuman_CaretTab`, `TestHuman_CaretMultibyte`, `TestHuman_CaretPastEnd` (a span past the end of the line is cut there), `TestHuman_NoSourceNoCaret`, `TestWarning_Header` (`warning[M3030]:`, the rest equal to `Human`), `TestJSON_Span` (`where.span` present only when set), `TestIO_WarnKeepsExit` (`core_test.go`); the `pipeline` tests for each code above assert `Where.Span`.
- [ ] **Commit** `feat(errs): caret under the source line; warning rendering`.

### Task F-2: coverage floors in the gate

- [x] **Files:** create `internal/archtest/coverage_test.go` (package `archtest`, to reuse `layerOf`), `internal/archtest/coverage.txt`; modify `Makefile`; direct tests in each package under its floor (`internal/core`, `internal/store` known; the full list comes from the first measured run).
- [x] `Makefile`: `cover:` makes its profile with `mktemp`, runs `go test -race -covermode=atomic -coverpkg=./... -coverprofile=$$out ./...`, then `MILL_COVERPROFILE=$$out go test ./internal/archtest/ -run TestCoverageFloors -count=1`, and removes `$$out` on every exit path (`trap`), keeping the first failing status. `check:` uses `cover` in place of `test-race` (the same tests, run once). No path depends on `TMPDIR`; two sessions never share a profile.
- [x] `TestCoverageFloors` skips when `MILL_COVERPROFILE` is unset (so plain `go test ./...` stays fast). It merges the profile's blocks (with `-coverpkg` a block appears once per test binary: covered when any listing has a count above 0), sums covered and total statements per package, maps each package to its layer with `layerOf`, and fails for: a package under its layer floor (D39: L0 85, L1 95, L2 85, L3 85, L4 85, L5 75, L6 75, L7 70); a package under its `coverage.txt` line; a `coverage.txt` line under its layer floor; a line for a package that no longer exists. `-update` rewrites `coverage.txt` with each package's measured value rounded down to a whole percent, never lower than the line it replaces.
- [x] Before writing `coverage.txt`, the builder runs the measurement once, lists every package under its floor in the commit message, and adds direct tests until each is at its floor (`core` to 95 %, `store` to 85 %, and any other the list shows). A path that cannot be reached without fault injection is named in the commit message, not covered with a fake. The builder also compares one package with plain `go test -cover` to confirm `-race -covermode=atomic` gives the same number.
- [x] **Tests (first):** `TestCoverageFloors_Synthetic` (a written profile: an L4 package at 84.9 % fails, at 85.0 % passes; an unmapped package fails; a baseline line under its floor fails; a stale line fails), `TestCoverageProfile_Merge` (a block listed by two binaries, covered in one, counts once as covered; `atomic` and `set` modes both parse).
- [ ] **Commit** `build: coverage floors per layer in make check`.

### Task F-3: M1 fitness functions (archtest only)

- [x] **Files:** `internal/archtest/layering_test.go` (the `exceptions.txt` parser and the checks), its fixture table, `internal/archtest/layers.txt` if an `ext` line is missing; `internal/version/milestone.txt` (one line, `M1`; no `.go` file in the directory); `.golangci.yml` if the diff finds a missing rule. No other package's test files (goleak is F-7).
- [x] Checks added, in the style of A8: **A4** an L3 package imports L2; **A7** `internal/config/**` imports `engine/**`, `parthost`, `trigger/**` or `plugins`; **A9** a non-test import of an external module that is in neither the importing layer's `ext` list nor a lower layer's (the `ext` lines `layering_test.go:255` skips today; test files are exempt, as for A2); **A11** in `internal/archtest/exceptions.txt` only: an exception whose import no longer exists while its target package does, or whose `until` number (the digits after `M`; `-` never expires) is at or below the number in `milestone.txt`. The parser keeps `until` instead of dropping it (`layering_test.go:247`, `:284`, `:287`); **A14** a package other than `surface/cli/local` (later also `daemon/boot`, `assemble`) imports both `engine` and `parthost`, tests excepted.
- [x] Lint rules: diff every depguard and forbidigo rule in layers.md §8.2–8.3 against `.golangci.yml` for packages that exist; add the missing ones. "As built" lists any rule not added, with the reason.
- [x] If A9 is red on the real tree, the missing `ext` lines are added to `layers.txt` in this task, each named in the commit message.
- [x] **Tests (first):** one case per new check in the violation table (`layering_test.go:48`): `a4-store-imports-pipeline`, `a7-config-imports-engine`, `a9-unlisted-module`, `a9-test-import-exempt`, `a11-stale-exception`, `a11-expired-exception`, `a11-dash-never-expires`; `a14-second-root`; the real-tree check stays green.
- [ ] **Commit** `test(archtest): A4, A7, A9, A11, A14`.

### Task F-4: Ctrl-C kills an agent's grandchild; `budget-stop` and `cancel` examples

- [x] **Files:** `internal/testutil/echoagent/main.go`; create `internal/surface/cli/local/local_unix_test.go` (`//go:build unix`); `internal/surface/cli/main_test.go`; `examples/{budget-stop,cancel}.mill.yaml`; `internal/surface/cli/testdata/script/{examples,run_cancel}.txtar`.
- [x] `@echo:spawn-child <secs> <pidfile>`: the echo agent starts `sleep <secs>` in the echo agent's own process group (no `Setpgid`, so `proc`'s group kill reaches it), writes the child's pid to `<pidfile>.tmp`, renames it to `<pidfile>`, then waits for the child. `secs` is at most 6 digits; `pidfile` is one token.
- [x] `examples/budget-stop.mill.yaml`: one `agent: echo` node and `budget: {max_tokens: 10}`; the echo agent's reported usage exceeds it. `examples/cancel.mill.yaml` (F16): a comment that it is the Ctrl-C test fixture; inputs `secs` (default `317`) and `pidfile` (default `/tmp/mill-cancel.pid`); one `agent: echo` node, prompt `@echo:spawn-child ${{ inputs.secs }} ${{ inputs.pidfile }}`.
- [x] **Tests (first):**
  - `TestEcho_SpawnChild`: the pid file appears and names a live `sleep`.
  - `TestLocal_CancelNeverFailed` (in `local_unix_test.go`): `local.Run` on `cancel.mill.yaml` with `secs=318` and a pid file in `t.TempDir()`, the echo agent on a test `PATH` of its own plus `/usr/bin:/bin`. Wait for the pid file; cancel the context. After `Run` returns, poll `syscall.Kill(pid, 0)` until `ESRCH`, failing after 6 s (`proc`'s 5 s grace plus 1 s; polling outlasts a zombie). In `events.jsonl`: no `NodeRunFinished` with state `failed`, no `NodeRunStarted` for the node after the cancel, and the node's last `NodeRunFinished` is `cancelled`.
  - `examples.txtar` stanza `budget-stop`: `! exec mill run $EXAMPLES/budget-stop.mill.yaml --local`, stderr `M4101`. `! exec` cannot assert a code, so `TestMainRunBudgetStopExample` in `main_test.go` asserts exit 9.
  - `run_cancel.txtar`: the `run_signal.txtar` pattern with `--input secs=317 --input pidfile=$WORK/pid`: start in the background, wait for `$WORK/pid` with no fixed sleep, `kill -INT`, `wait`, stderr `cancelled · `, then poll `kill -0 "$(cat pid)"` in `sh` until it fails, with a 6 s deadline. No `pgrep`.
- [ ] **Commit** `test: Ctrl-C kills an agent's child; budget-stop and cancel examples`.

### Task F-5: `morning-brief-lite`

- [x] **Files:** `examples/morning-brief-lite.mill.yaml`; `internal/surface/cli/testdata/script/examples.txtar` (the guard `claude` moved to the top, before every stanza; the stanzas; the fixtures).
- [x] Nodes (F15):
  - `fetch`: `exec`, `io: text`. argv: `sh`, `-c`, a fixed script, `sh`, `${{ inputs.feed_a }}`, `${{ inputs.feed_b }}`. The script loops over `"$@"`; for each URL it makes a temp file with `mktemp`, runs `curl -fsSL --max-time 30 -o "$f" "$u" || exit 1`, then `head -c 40000 "$f"`, and removes the file. The URLs are positional arguments only, never part of the script text.
  - `summarize`: `agent`, `in: fetch`, `agent: ${{ inputs.agent }}`. The prompt puts the feed text first, then "Summarize the two feeds above as at most 8 bullets, newest first, one line each with its link."
  - `append`: `sh`, `io: text`, `in: summarize`. The summary arrives on stdin only. `run:` templates only `inputs.notes` (with `json()`, as `nightly-vuln-sweep-lite` does) and never item data: it creates the folder, appends a `## <date>` heading and stdin (`cat >>`) to `<notes>/brief.md`, and prints the file path.
  - `outputs: {brief: ${{ nodes.append.item }}}`; `budget: {max_tokens: 100k}`.
- [x] **Tests (first):**
  - The guard `claude` (exits 99) is on `PATH` from the first line of `examples.txtar`.
  - Happy path: `exec mill run $EXAMPLES/morning-brief-lite.mill.yaml --local --input agent=echo --input feed_a=file://$WORK/a.xml --input feed_b=file://$WORK/b.xml --input notes=$WORK/notes`. The fixtures are one line each, under 40 bytes, so both fit in the 200 bytes the echo agent echoes (`echoagent/main.go:60`). `$WORK/notes/brief.md` has today's heading and both fixture lines. A second run appends a second heading.
  - Injection: fixtures holding `$(touch pwned)` and `"; touch pwned #` run to `done`, and `! exists pwned` (checked in `$WORK` and in the notes folder).
  - Failure: `feed_b=file://$WORK/missing.xml` fails with `M5201` and leaves `brief.md` as it was.
  - Size: a fixture of 50 000 bytes reaches the agent as at most 40 000 bytes (the echo agent's `read` count, or a line of the fixture past byte 40 000 that must not appear).
  - `TestLint_ExamplesClean` (F-6) covers this file.
- [ ] **Commit** `feat(examples): morning-brief-lite`.

### Task F-6: `mill lint` and `M3030`

- [x] **Files:** create `internal/pipeline/{unconnected,unconnected_test}.go`, `internal/surface/cli/local/{lint,lint_test}.go`, `internal/surface/cli/lint.go`, `internal/surface/cli/testdata/script/lint.txtar`, `internal/errs/explain/M3030.md`; modify `internal/errs/codes.go`, `samples_test.go`, goldens; `internal/surface/cli/local/local.go`; `internal/surface/cli/{main.go,main_test.go}`.
- [x] **Interfaces produced:**
  ```go
  // pipeline
  // Unconnected returns one M3030 warning per declared output port that
  // nothing reads, for nodes with two or more declared ports (Node.Ports
  // minus "error"). Sorted by node position, then port.
  func Unconnected(g *Graph) []*errs.Error

  // surface/cli/local
  // Lint parses and compiles file exactly as Run does, without settings or
  // inputs, and returns the M3030 warnings. err is the first parse or
  // compile error.
  func Lint(file string) (warnings []*errs.Error, err error)
  ```
- [x] `local.Run` and `local.Lint` share `compile(file string) (*pipeline.Graph, error)` (read, `Parse`, `NewEnv`, `Compile`) and `registry(clk) *parthost.Registry` (today's eleven `Register` lines). `Run` keeps loading settings before `compile` (slice E, As built) and keeps `checkInputs`.
- [x] `Unconnected` finds readers itself: every `InRef` in every node's `In` (an empty `Port` covers what `spec.go:142` says it covers), and every node id that `Template.Refs()` returns for each template in each node's `With` tree, `PerItem`, `When`, and each `Output.Expr`. A referenced node has every port connected. `assert`'s `else` port counts only when the node's `with.else` is the literal `route`.
- [x] `M3030` in the registry: class `user`, title `branch port not connected` (spec §29.4). Headline `port %q of node %q is not read by any node`; help `read it with "in: <node>.<port>", or ignore this warning: items sent there are dropped`; position the node's `Pos`, span `len(id)`.
- [x] `mill lint <file>... [--json] [--strict]` (F4). Human mode: each warning with `o.Warn`, each error with `o.Explain`, then one summary line on stderr (`2 files · 1 error · 1 warning`). `--json`: one document on stdout, `{"files":[{"file":…,"ok":bool,"error":<§29.3 object or null>,"warnings":[…]}]}`, nothing on stderr. An unknown flag is `M1301` with a did-you-mean; `lint` joins `commands` and `usage`.
- [x] **Tests (first):**
  - `TestUnconnected_Table`: `if` with only `true` read warns for `false`; both read: none; `nodes.x.items` in another node's `with`: none; in `when`: none; in `outputs`: none; `needs: [x]` only: warns; an `sh` node whose `error` port nothing reads: none; a one-port part: never; `assert` with `else: route` and `else` unread: warns; `assert` with `else: fail` (or none): none; `check` with `false` unread: warns.
  - `TestLint_SameErrorAsRun`: one fixture each for `M1201`, `M1308`, `M3001`, `M3010`, `M3011`, `M3012`, `M3013`; same code, `Where` and exit code from `lint` and from `run`.
  - `TestLint_WarningExit0`, `TestLint_StrictWarningExit5`, `TestLint_MissingFileExit2`, `TestLint_NoFileM1308`, `TestLint_JSONShape`.
  - `TestLint_ExamplesClean`: every `examples/*.mill.yaml` has no error and no warning.
  - `lint.txtar`: human output with the caret line under an unknown node; `--json` leaves stderr empty.
  - The `M3030` sample, page and goldens that `errors-check` requires.
- [ ] **Commit** `feat(cli): mill lint with M3030 unconnected-port warnings`.

### Task F-7: invariants 4 and 5; goleak; docs

- [x] **Files:** `internal/store/rundir_test.go`; `internal/parts/builtin/sh/sh_test.go` (or `local_test.go`, if the log files are only written end to end); the `TestMain`s below; `CHANGELOG.md`, `docs/agents/HANDOFF.md`, `examples/README.md`, `docs/spec/29-errors.md` (the caret art, R-m2), this file's checkboxes and an "As built", [milestones.md](milestones.md) § M1.
- [x] **Tests (first):** `TestStore_EventsAppendOnly` (append 100 events; after each, the file's earlier bytes are unchanged and it never shrinks), `TestLogs_ByteFaithful` (an `sh` step prints `\x00\xff`, an ANSI colour sequence and invalid UTF-8 to stdout and to stderr; `logs/<nr>.out.log` and `.err.log` are byte-equal to what it printed). If either fails, the fix lands in this task with that test.
- [x] goleak (after every other task, since it edits `cli_test.go`): `goleak.VerifyTestMain(m)` in `agent_test.go:29`; in `cli_test.go:14`, `testscript.Main` gets a `TestingM` wrapper whose `Run` calls `m.Run()` and then `goleak.Find()`, so the re-exec'd `mill` subprocesses are not checked; a new `TestMain` with goleak in `internal/parthost`, `internal/proc`, `internal/parts/builtin/sh`, `internal/parts/builtin/cmd` and `internal/surface/cli/local`, the packages whose tests start processes or goroutines. A leak found is fixed in its own commit, with a test; one that needs engine work is reported, not patched here.
- [x] Docs: `examples/README.md` entries for `retry-rate-limit` (owed by slice E), `budget-stop`, `cancel` and `morning-brief-lite`, and the two crontab lines with `--local`. HANDOFF §0 "Waiting on the user": the two `--local` crontab lines replace the M0 one. Spec §29.2: the `M3012` example's header column, caret column and token agree. milestones.md § M1: the cuts F2, F3, F9–F11; criterion 2's `sh` curl reads `exec` curl; criterion 5's wording (F11).
- [ ] **Commit** `docs: M1 slice F state` (goleak and test commits before it).
- [ ] Push and PR need the user's go-ahead.

### Task F-8: Windows build and unit tests in CI (headless D3)

- [x] **Files:** create `internal/proc/proc_windows.go`, `internal/surface/cli/main_unix_test.go`; modify `internal/surface/cli/main_test.go` (move `TestMainRunSIGTERM` out), `Makefile`, `.github/workflows/ci.yml`.
- [x] `proc_windows.go`: the same exported API as `proc_unix.go`; `Start` returns a plain error, `proc: running commands is not supported on windows (tier 2, ADR-030)`. No new error code: L0 returns plain errors and the callers already wrap a start failure (`cmdio` and the parts: `M5201`; the agent part: `M6300`).
- [x] `TestMainRunSIGTERM` (it calls `syscall.Kill`, `main_test.go:262`) moves to `main_unix_test.go` with `//go:build unix`. F-4's `local_unix_test.go` is already tagged.
- [x] `Makefile`: `vet-windows:` runs `GOOS=windows go vet ./...` (it compiles the tests too); `check:` gains it. `test-windows:` runs `go test` on every package whose non-test dependencies do not include `internal/proc`, and not `internal/proc` itself, from `go list -f '{{.ImportPath}} {{join .Deps " "}}' ./...`.
- [x] `ci.yml`: a `windows` job on `windows-latest`, `shell: bash`, runs the `test-windows` package list with `go test` (no `make check`: lint, `govulncheck` and the race detector stay on ubuntu and macos). It is required, like the other jobs.
- [x] A test in that list that fails only on Windows (path separators, `HOME` against `USERPROFILE`, file locking on cleanup) is fixed if it is a test bug, or skipped with `t.Skip("windows: <reason>")` and listed in "As built" if it needs a process. A failure in non-test code is reported, not patched here.
- [x] **Tests (first):** `TestStartUnsupported` in `proc_windows_test.go` (`//go:build windows`: `Start` returns the error and starts nothing); `make vet-windows` green on macOS; the `windows` job green on the PR.
- [ ] **Commit** `build: windows build and unit tests in CI`.

**Build order:** two lanes, so no two builders share a file.

- **Lane A (one builder; owns every `surface/cli` test file, `examples/` and the testscripts):** F-0 → F-4 → F-5 → F-6 → F-8. F-6 starts only after F-1's commit (it needs `WithSpan`, `Warning`, `Warn`, and both edit the `errs` goldens). F-8 starts only after F-2's commit (both edit the `Makefile`).
- **Lane B (one builder; `errs`, `pipeline` spans, `archtest`, the `Makefile` cover target, direct tests in under-floor packages):** F-1 → F-2 → F-3.
- **F-7 last**, after both lanes: its goleak edits touch `cli_test.go` and `agent_test.go`, and its docs describe the built slice.

No task changes `internal/engine`; F-4 and F-7 only add tests around it, so `runEngine`'s invariants cannot move.

**Sizes:** F-0 0.1 d, F-1 0.5 d, F-2 1 d, F-3 0.5 d, F-4 0.5 d, F-5 0.5 d, F-6 0.75 d, F-7 0.75 d, F-8 0.5 d: about 5.1 d of work. Wall time about 3.1 d: lane A about 2.35 d, lane B about 2 d, then F-7.

### Open doubts

1. **Windows past `proc`.** The review counted the files that block a Windows build by grep, because `proc` masks every later error. F-8 may find more; a test-only one is fixed or skipped there, a non-test one is reported.
2. **`TestLint_ExamplesClean` may find a real `M3030`.** If an example drops a branch on purpose, it changes to read the port. If several do, review focus 4's rule is too strict and `discard` (F8) comes back.
3. **`-coverpkg=./...` credits a package for any test that runs it** (F13). That is weaker per package than direct tests, but it is one rule for every package; the per-package baseline still stops it from falling.
4. **The feed defaults are not measured.** The 40 000-byte cut bounds the prompt whatever they hold; what it does not prevent is a summary of only the oldest entries if a feed lists oldest first. Both defaults list newest first by convention (not verified).
5. **goleak across the new `TestMain`s** may find leaks no one has seen. Each fix is its own commit; one that needs engine work is reported, not patched in F-7.
6. **Slice size.** The slice table said 1 d; after the cuts and the review it is about 5.1 d of work (3.1 d of wall time), mostly gate work (F-2, F-3, F-8, and the tests in F-4 and F-7). Every gate task maps to an exit criterion or to headless D3.

### As built (2026-12-06)

Built on `feat/M1g-cli`, uncommitted, by the main session and three builder agents on disjoint files (lane A: F-0, F-4, F-5, F-8; lane B: F-1 with the `errs`/`pipeline` half of F-6, then F-3 and F-2). `make check` is green on macOS, including `vet-windows` and `cover`; `GOOS=windows go build ./...` and `go vet ./...` pass. Not yet run: the ubuntu and `windows` CI jobs, an independent code review of the diff.

Where the build differs from the tasks above:

- **Caret and columns (F-1).** Every positioned error with a source line now gets a caret line, replacing the closing `│`; with no span it is one `^`. `refOffset` now points at the name, not at `${{`, so `M3012`/`M3013` columns moved (two existing assertions updated: 10:17 → 10:27, 9:14 → 9:24). `M3011` with a port points at the port; a bare `in: x` underlines the id. `Graph` gained `File` and an unexported copy of the source lines, so `Unconnected` can fill `Where.Source`.
- **`M3030` (F-6).** `Compile` never puts `"error"` in `Node.Ports`; `Unconnected` filters it anyway. `assert`'s `else` counts only when `with.else` is the literal `route` (a templated `else` never warns). `TestUnconnected_Table` has 17 cases. Every example lints clean (open doubt 2 did not happen).
- **`local.compile` (F-6)** takes the registry, `compile(file, reg)`, since `Run` needs the same registry for the engine. The lint tests live in a new `surface/cli/lint_test.go`, not `main_test.go`, so lane A kept its file.
- **Coverage (F-2).** Under floor at the first `-coverpkg=./...` run: `core` 85.7 % (L1 95), `partproto/conformance` 88.1 % (95), `store` 78.4 % (85). `conformance` (98.4 %) and `store` (86.6 %) got direct tests (`conformance_test.go`, `rundir_cover_test.go`). `core`'s only uncovered statement was the `panic` after `crypto/rand.Read`, unreachable since Go 1.24 (it crashes instead of returning an error); the branch is removed and `core` is 100 %. Not covered in `store`: chmod, write, fsync and rename failures on a healthy file (fault injection). Plain `go test -cover` and the race/atomic run agree for `store` and `conformance`. `coverage.txt` was written from the final tree.
- **A11 (F-3)** found two stale `archtest/exceptions.txt` lines (`cli/local → store`, `cli/local → agents`): removed; re-add `store` when M2's `runs --store` imports it. A9 skips `internal/core` (A8 already reports its imports). Lint rules added to `.golangci.yml`: `L4-execution`, `L4-engine-ports`, `L5-integration`, `L5-config-is-data`, `L7-cli-local-root`. Not added (no such package yet): `L4-adapters-not-engine`, `L6-service`, `L7-milld-main`. forbidigo already matched §8.3.
- **Echo agent (F-4).** `spawn-child` builds the child with `proc.Command` (forbidigo allows no other `exec.Command`) and never calls `proc.Start`, so the child stays in the agent's process group. `echoagent` therefore depends on `proc` and is not in the Windows test list.
- **`morning-brief-lite` (F-5).** The fetch script prints a newline after each `head -c 40000`, so a cut feed does not run into the next one. The prompt carries the fetched lines as `${{ json(items) }}` before the instruction. `append` expands a leading `~/` in `notes` itself. The size stanza checks the cut through the token budget (the echo agent reports bytes read as tokens): a 50 000-byte feed passes `--budget-tokens 41k` and stops at `30k`. The injection stanza feeds `$(touch pwned)` and `"; touch pwned #`, asserts `! exists pwned` in `$WORK` (the steps' working directory) and in the notes folder, and checks the text landed in `brief.md` verbatim.
- **goleak (F-7)** in `parthost`, `proc`, `parts/builtin/sh`, `parts/builtin/cmd`, `surface/cli/local` (new `leak_test.go` files), `agent_test.go` and `cli_test.go` (a `TestingM` wrapper), plus `engine` as before. No leak found.
- **Windows (F-8).** The CI job computes its package list inline in bash (no `make` on the runner). Follow-up (2026-12-06): the list now **includes `internal/proc` itself** (the task text left it out, so `TestStartUnsupported` never ran); the job fails if `proc` is missing from the list, and `make test-windows` uses the same rule. 23 packages under `GOOS=windows go list`. `TestExpandTilde` expected `/`-joined paths; it now uses `filepath.FromSlash`, since `filepath.Join` uses `\` on Windows. First Windows CI run (PR #8) failed two packages, both fixed: `errs` (`TestGolden`, `TestExplain_EveryCodeHasPage`, `TestHuman_Caret`), because Git for Windows checks text out as CRLF, which also would have embedded CRLF `mill explain` pages in a Windows build; a root `.gitattributes` (`* text=auto eol=lf`) makes every checkout LF (reproduced locally with `core.autocrlf=true`: FAIL without it, ok with it). `paths` (`TestDataDir`): the code was wrong on Windows; `DataDir` now defaults to `%APPDATA%\mill` there and ignores `XDG_DATA_HOME` (spec §20, storage.md), with the Unix default in `paths_unix.go` and per-OS tests. No Windows-only test failure could be checked: that waits for the first CI run. Lint found four issues in the new code (`errcheck`, `gosec`, `gofmt`, `forbidigo`); all fixed.
