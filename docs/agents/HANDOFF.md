# Handoff: start here

For the next coding agent on mill. Read this first, then follow the onboarding order. Last updated 2026-12-07 (Mermaid pipelines P2 to P9 built on `feat/mermaid-compile`, uncommitted, see §0 "Mermaid pipelines"); before that 2026-12-06 (M1 slice F built, uncommitted). Before that, 2026-11-13: M0 weekend prototype code is complete on branch `feat/M0-weekend-prototype` (worktree `../mill-M0`); the nightly dogfood run (plan Task 11) is in progress. M1 slices A (errors, `mill explain`), B (parts contract, ports, eight new parts) C (run actor, parallel node-runs, `each`, `when`, `on_error`, replayable event log) and D (retries, node timeouts, token budget) are built on `feat/M1a-errors` (`../mill-M1`), `feat/M1b-parts` (`../mill-M1b`), `feat/M1c-engine` (`../mill-M1c`) and `feat/M1d-reliability` (`../mill-M1d`), each stacked on the one before.

## 0. Session handoff (2026-12-06): where the work stands

Written by the agent that built M0 and M1 slices A to D (2026-11-13), updated 2026-12-06 after slice E and again after slice F were built, for the agent that continues. **This section is the current truth; where a later section disagrees, this one wins.** The copy of this file on `main` is stale (it still says "no code"): read the one on the tip branch, in `../mill-M1e`.

### Mermaid pipelines (2026-12-07)

Plan: [../plans/backend/mermaid.md](../plans/backend/mermaid.md) (owner answers §4.0). Worktree `../mill-mm-compile`, branch `feat/mermaid-compile`, all uncommitted (the manager signs). `make check` is green.

- **The format.** A pipeline is `<name>.mmd` (Mermaid, the v1 subset) plus `<name>.lua` (a data-only spec file). YAML is gone: the parser, input inference, `go.yaml.in/yaml/v4` and every `*.mill.yaml`. `M2101` and `M3021` are retired (`retired` in `internal/errs/codes.go`; `mill explain` still answers for them). User docs: [../pipeline-format.md](../pipeline-format.md), [../quickstart.md](../quickstart.md).
- **Packages.** `internal/mermaid` (lexer, parser, canonical printer, P2), `internal/luaapi` (sandbox loader, P3), `internal/pipeline` (`CompileMermaid`, `CheckDiagram`, P4), `internal/render` (layout and canvas, P6), `internal/surface/cli/local/pair.go` (reads the pair, resolves names in `.mill/pipelines` then `~/.config/mill/pipelines`).
- **Commands (P7).** `validate` (alias `lint`), `render`, `fmt`, `new`, `edit`, `import`, `export`; `render`/`validate`/`fmt` read stdin only when it is a FIFO or a regular file (or `-` is given), never a terminal, `/dev/null` or a socket; `run` reads the pipeline only from a file.
- **Live run (P8).** On a terminal `mill run` draws the diagram on stderr and repaints node states from `engine.Options.OnEvent` (no new layout); a resize (SIGWINCH) lays it out again; a diagram taller than the terminal shows its top rows and a note. Items stay on stdout.
- **Owner rules added 2026-12-07.** A start's successor that also has other edges in is skipped like any node when those inputs are skipped (spec §7.4, `TestEngine_StartSuccessorSkippedWithItsInputs`).
- **Built after P9 (2026-12-07).** `new --from template:<id>|pipeline:<p>` (templates `blank`, `branch`), `validate --fix [--code] [--node]` (typo fixes with one close match: `errs.Fix`, `FixTypo`), `render <run>` (each run freezes its pair in `runs/<id>/pipeline/`; states replayed through the live view's fold), `--help`/`-h`/`mill help <cmd>` on every command. README, STRUCTURE.md and the docs/agents interface and glossary docs now describe the pair.
- **Not built.** The spinner animation, part names on render cards, policy fixes (`M3203`/`M3204` need policy first), run selectors like `issue-to-pr#43` (render takes a run id or prefix).
- **Worker notes:** `notes-P5-P8.md` in the worktree (untracked).

### The stack

Nothing is pushed and nothing is merged. Six branches, each stacked on the one before, each in its own worktree next to the main checkout (`~/Documents/personal/dev/mill`):

| Branch | Worktree | Tip | What it adds | Plan section |
|---|---|---|---|---|
| `feat/M0-weekend-prototype` | `../mill-M0` | `7ea8db2` | `mill run`: `sh`, `agent`, `stdout`; JSONL items; run directory | [M0 plan](../plans/backend/M0-weekend-prototype.md) |
| `feat/M1a-errors` | `../mill-M1` | `db46c6e` | Coded errors with classes, `mill explain`, exit codes by class, `make errors-check` | [M1 plan](../plans/backend/M1-engine-core.md), slice A |
| `feat/M1b-parts` | `../mill-M1b` | `b2e0e63` | Part contract (Open, Session, Emitter), `parthost.Guard`, ports and `in: node.port`, `exec`, `check`, `map`, `filter`, `if`, `assert`, `fail`, `noop`, skipping of branches not taken | slice B |
| `feat/M1c-engine` | `../mill-M1c` | `473c751` | Run actor and workers, scheduler, `mode: each`, `when`, `on_error: continue`, `needs`, typed events and the `fold` reducer | slice C |
| `feat/M1d-reliability` | `../mill-M1d` | `c992176` | `retry`, `timeout`, `budget.max_tokens`, `--budget-tokens`, exit 9 | slice D |
| `feat/M1e-agents` | `../mill-M1e` | `1699116` + uncommitted | Agent failures classified (`M6201`–`M6204`), read-only claude retried on rate limits, model pass-through, `MILL_MAX_CONCURRENT_*` settings (`M8002`), `retry-rate-limit` example | slice E |
| `feat/M1g-cli` | `../mill-M1g` | `8115453` (slice E committed, review fixes) + uncommitted slice F | `mill run --local`, `mill lint` with the caret line and `M3030`, `morning-brief-lite`, `budget-stop` and `cancel` examples, `@echo:spawn-child`, coverage floors (`make cover`), archtest A4/A7/A9/A11/A14, goleak in 8 packages, Windows build (`proc_windows.go`, `make vet-windows`, a `windows` CI job) | slice F |

`make check` is green on every tip, and on slice F's working tree (2026-12-06). Slice E is committed (`3e24a43`), with the review fixes on top (`8115453`); **slice F is built but not committed**. `main` (`e24c073`) has moved since M0 branched (spec v2.3, ADR-055 and ADR-056), so the stack needs a rebase onto `main` before the first merge; expect conflicts in this file and in `docs/plans/README.md` only (no code is on `main`).

### Waiting on the user

Ask about these first. Item 3 (spec edits) and item 4 (D2–D4) were answered on 2026-12-06.

1. **M0 and M1 exit criterion 2 cannot close until the crontab lines are installed** (M0's Task 11 needs three nightly runs; M1 needs both dogfood pipelines on `--local`). The agent may not run installs or edit the crontab; show the user the commands (since slice F, `--local` replaces the M0 line):
   ```sh
   cd ~/Documents/personal/dev/mill-M1g && go install ./cmd/mill && mkdir -p ~/.local/state/mill
   # then, with crontab -e:
   30 3 * * * PATH=/opt/homebrew/bin:/usr/bin:/bin $HOME/go/bin/mill run --local $HOME/Documents/personal/dev/mill-M1g/examples/nightly-vuln-sweep-lite.mmd >> $HOME/.local/state/mill/vuln-sweep.log 2>&1
   0 7 * * * PATH=/opt/homebrew/bin:/usr/bin:/bin $HOME/go/bin/mill run --local $HOME/Documents/personal/dev/mill-M1g/examples/morning-brief-lite.mmd >> $HOME/.local/state/mill/morning-brief.log 2>&1
   ```
   `morning-brief-lite`'s feed defaults (`go.dev/blog/feed.atom`, `github.blog/feed/`) were never fetched by an agent (no network approved); the 40 000-byte cut bounds the prompt whatever they hold. Its first real run is the user's. Then finish `docs/plans/backend/m0-findings.md` (run log rows 1 to 3 and the empty sections).
2. **Push.** The repo is public; pushing and opening PRs needs the user's word ("push"). Then: rebase the stack onto `main`, push the five branches, open stacked PRs (M0 into `main`, each slice into the one below), and get an independent code review of each PR. **The code of M0 and of slices A, B and C has had no independent code review yet** (their plans were reviewed; only slice D's engine diff was code-reviewed).
3. **Spec edits: answered.** The user's "apply spec" on 2026-12-06 applied the spec edits below; another session made them, and its files (`docs/spec/**`, `docs/plans/headless-1.0.md`) have the details. Kept for history:
   - Applied without asking, in slice B (commit `b2e0e63`): `docs/spec/10-builtin-parts.md` (`with` keys of `exec`, `check`, `map`, `filter`, `if`, `fail`) and `docs/spec/08-expressions.md` (`nodes.x.items` is every port's items). The user may say "revert spec".
   - Proposed, not applied (listed under "As built" in slices C and D of the M1 plan): `when` is per node; an output that reads a node with no items is `null`; `on_error: route` is after 1.0; a token budget cancels everything live; `retry.on` takes `code:`; `budget` has only `max_tokens`. The user may say "apply spec".
4. **Decisions in [../plans/headless-1.0.md](../plans/headless-1.0.md) §6: answered.** D2 (mark 1.0 in spec §28), D3 (Windows not in exit criteria) and D4 (cut `mill pipe`) were accepted on 2026-12-06; see that file for the details.
5. **Slice E decisions:** E1 (Lua cut to 1.x), E8 (codex cut to 1.x), E14 (one paid recording call) and E15 (`--restricted` on claude) are the user's, 2026-12-06. The rest of E2–E13 are the agent's call, open to veto (M1 plan, slice E, Decisions).

### What to do next

1. **Finish M1 slice E** (built 2026-12-06; see the M1 plan, slice E, "As built"). Left: an independent code review of the E-3 to E-5 diff (attack: only a `ReadOnly` entry is retried; transcript text never classifies a failure; no test can run the real claude), the commits, and the docs the slice made stale outside the plan (`milestones.md`, `configuration.md`, `errors.md` T3, `CONVENTIONS.md` still says `M8` is "Lua config", `examples/README.md` has no `retry-rate-limit` entry). Lua, codex, structured output, `max_cost_usd`, streaming usage and `cancel_grace` were cut or moved (E1–E5, E8).
   - What changed for users: claude runs with `--tools Read,Grep,Glob --strict-mcp-config --restricted` (read-only tools, no MCP, no settings files, hooks or plugins); a rate-limited or overloaded read-only agent is retried by the default policy; claude's input tokens now include cached input (the recorded call counts 17966, not 2), so token budgets trip much sooner.
2. **Finish M1 slice F** (built 2026-12-06 on `feat/M1g-cli`, uncommitted; `make check` green on macOS; see the M1 plan, slice F, "As built" and the exit-criteria table). Left: an independent code review of the diff (attack: `M3030` false positives; feed text reaching a shell in `morning-brief-lite`; the caret column with tabs and multibyte runes; `make cover` failing closed; `TestLocal_CancelNeverFailed` and `run_cancel.txtar` flakes), the commits in the plan's order, and the first CI run, which is the only proof of the ubuntu and `windows` jobs. Cut or moved by slice F: `--each` (1.x), `--dry-run` (M3), `mill runs --store` (M2), `--verbose` (1.x), `mlog` and `metrics` (M2), benchmarks (1.x).
3. Then M2 (daemon) and M3 (code parts) side by side, per [../plans/headless-1.0.md](../plans/headless-1.0.md) §3. Work moved to them by M1: store group commit, item commit protocol and `run.lock` (M2); `store/cas`, `redact`, the secrets broker and the node `env` key (M3).

### How the work has been done (keep doing it)

The user asked the agent to act as CEO, CTO and CPO: make the product and scope calls, record them, and flag them for veto. The loop for every slice:

1. **Plan** the slice in the M1 plan: goal, architecture, what is not in it, review focus, a Decisions table, tasks with tests named first. Cut by the 1.0 rule and record each cut as a decision.
2. **Independent plan review** by a separate agent before code. Give it the files and specific doubts, not conclusions. Every review so far changed the design (11, 14, 18 and 13 findings); fold the findings into the plan as a table that overrides the task text, and commit that.
3. **Build with subagents** (the user asked for this from slice D on). Pure leaf packages in parallel; one agent for the piece that touches the actor. Each brief names the files the agent may touch, forbids commit and `make check` while others share the worktree, and asks for the commands it ran with their output. The main session runs the gate itself, reads the risky diff, and commits.
4. **Independent code review** of the risky diff before the commit (done for slice D; it found two real bugs). Tell the reviewer the invariants to attack.
5. **Docs commit:** "As built" in the plan, CHANGELOG, this file, the backend plan files the slice made stale, an example with a testscript.

Things that bit, so they do not bite again:

- **`make check` now runs `cover`, not `test-race`** (slice F): the same race tests with `-coverpkg=./...`, then `TestCoverageFloors` against `internal/archtest/coverage.txt` (D39 floors per layer; a package may not drop under its line). New tests that raise a number: rewrite the file with `MILL_COVERPROFILE=<profile> go test ./internal/archtest -run 'TestCoverageFloors$' -args -update` (it never lowers a line). `make vet-windows` vets the module and its tests for Windows; a Unix-only test needs `//go:build unix` or a `_unix_test.go` name.
- **A positioned error's golden includes the caret line** (slice F). Changing a column or span in `pipeline` changes the `errs` goldens: `go test ./internal/errs/ -update`.
- **This machine's Bash pre-tool hook** rejects some multi-line commands (heredocs, inline scripts) as "Force-push is blocked" although nothing is pushed. Use the Write or Edit tools, or a script file in the scratchpad.
- **Two linters at once fail** with "parallel golangci-lint is running" (another session or a subagent holds the lock). Run it by hand: `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0 run --allow-parallel-runners ./...`, then `make vuln layering errors-check`.
- **No test may run the real claude** (it is in `/opt/homebrew/bin` and is paid). Agent unit tests set `PATH` to a fake or echo dir plus `/usr/bin:/bin`; testscripts keep the inherited `PATH` (it holds the `mill` test binary) and put a guard `claude` that exits 99 first. Slice E's first build ran the real claude once by accident through a test that inherited `PATH`.
- **A new error code needs four things in the same commit** or `make errors-check` fails: a line in `internal/errs/codes.go`, a sample in `internal/errs/samples_test.go`, a page `internal/errs/explain/<CODE>.md`, and goldens (`go test ./internal/errs/ -update`). It must be used by non-test code, in a layer its range allows (`internal/errs/errscheck/errscheck_test.go`, `allowed`). Exceptions with an expiry are in `internal/errs/errscheck/exceptions.txt` (the three `internal/engine` lines once marked `M1c` are now `-`, each with a reason). **The `until` column is not checked by the test**: it is advisory. Only a stale line (the package no longer creates the code) fails.
- **Engine invariants** are checked by the test helper `runEngine` (`internal/engine/engine_test.go`): only the run actor appends events, writes items and changes state; every worker sends exactly one report; replaying `events.jsonl` through `fold` equals the actor's state; the scheduler is drained; goleak is clean. Write engine tests through it, and use the fake clock (`BlockUntil`, `Advance`) rather than sleeping.
- **Testscripts must not sleep for synchronisation.** The Ctrl-C script flaked twice until it waited on a marker file.
- **`! exec` in a testscript cannot assert an exit code.** Exit codes are asserted in `internal/surface/cli/main_test.go`.
- **A subagent without a shell reviews by reading only.** Check what it could run before trusting "checked".
- **Signed commits:** signing has worked every time (1Password SSH key); never bypass it. Commit messages end with the `Co-Authored-By` line the session's instructions give.
- **Other sessions share this machine.** A session working in `~/Documents/personal/dev/rex` asked about uncommitted edits there; this work never edits rex (the vuln-sweep example only scans it).

### Known loose ends

- `docs/plans/backend/m0-findings.md` is a draft: run 0 only, most sections empty.
- `examples/README.md`'s cron line points at the main checkout, which has no `examples/` until M0 merges.
- `internal/errs/samples_test.go`: the `M1301` and `M1308` samples show the older `mill run` usage line (fixtures; harmless).
- `run.json` does not carry the run's `reason`; the `--json` record and `RunFinished` do.
- The `stdout` part is flagged idempotent, which is wrong but harmless today.
- A node that has only `needs:` or `when:` references is treated as a source and can receive `--stdin` items.
- Sections 2, 5 and 6 below were updated slice by slice and are roughly right; section 6's heading still says M0 is next.

### Known risks

- A `${{ }}` template inside an `sh` part's `run:` is shell injection: item data becomes shell syntax. Use the `exec` part (argv, no shell) for templated arguments (spec §10).

## 1. Onboarding order

1. [../../README.md](../../README.md): what mill is, status.
2. [../spec/01-summary.md](../spec/01-summary.md) and [../spec/02-principles.md](../spec/02-principles.md): what mill is for and the 16 principles that decide arguments. Read the principles twice; they override everything below them.
3. [../../CONTRIBUTING.md](../../CONTRIBUTING.md): the gate, commits, PR checklist, independent review.
4. [AGENTS.md](AGENTS.md): authority order, safe vs careful edits, what never to do.
5. [README.md](README.md): module map and "where to start" per task.
6. [../STRUCTURE.md](../STRUCTURE.md): where docs and code go.
7. [../plans/README.md](../plans/README.md): how plans are named and written; then the plan for your task.
8. The spec section and module doc (`modules/*.md`) for the area you touch.

The spec is split: one file per section in `docs/spec/` (start at [../spec/index.md](../spec/index.md)). `spec.md` is only a pointer.

## 2. Current state

| Thing | State |
|-------|-------|
| Spec | **v2.2**, split into `docs/spec/NN-*.md` (start at [../spec/index.md](../spec/index.md)). v2.1 applied the 2026-11-11 decisions; v2.2 (2026-11-12) adds the 4-step wizard, the global `:` command line and the local-LLM drafter |
| Decisions | All open decisions are decided: backend D1–D30, editor 1–30, spec issues S1–S31 (ADR-024 to ADR-044); wizard 1–13 and command line 1–9 (ADR-045 to ADR-053). See [DECISIONS.md](DECISIONS.md) |
| Mockups | `mockups/v2/index.html` is the current TUI prototype and matches spec v2.2 (wizard v2, `:` command line, drafter settings, confirm swallows `:`); v1 is frozen. Prototype-only switch: `:set drafter.simulate_down=true` |
| Backend plan | Accepted: [../plans/backend/00-overview.md](../plans/backend/00-overview.md), milestones M0–M11. Refined 2026-11-12 (accepted, ADR-054): layered design in [../plans/backend/layers.md](../plans/backend/layers.md), cited sources in [../plans/backend/references.md](../plans/backend/references.md), nine new topic files, open decisions D31–D41 |
| Editor plan | Accepted: [../plans/editor.md](../plans/editor.md), phases E0–E7. Wizard and command line: [../plans/wizard.md](../plans/wizard.md), [../plans/command-line.md](../plans/command-line.md), both accepted |
| Overviews | [../design.md](../design.md) (product) and [../tech.md](../tech.md) (stack), one page each |
| Code | M0 on branch `feat/M0-weekend-prototype`, not merged: `mill run` with `sh`, `agent` (`claude`, `echo`), `stdout`; packages `core`, `errs`, `expr`, `pipeline`, `store`, `parthost`, `parts/builtin/*`, `proc`, `agents`, `engine`, `surface/cli`. `make check` passes. `main` has no code yet |
| Git | Repo `github.com/TristanBietsch/mill` (public), branch `main`, remote `origin`. All mill work is committed there |
| License | MIT ([../../LICENSE](../../LICENSE)) |
| `TODO.md` | The user's list. Do not tick or edit lines unless asked |

## 3. The gate

```sh
make check   # vet, race tests, lint (host + windows), coverage floors, govulncheck, errors-check, layering
```

Run it before every PR. It does not exist yet: the first code PR creates `go.mod`, the `Makefile`, `.golangci.yml` and CI, copied from rex and adapted ([../plans/backend/tech-stack.md](../plans/backend/tech-stack.md) §4, §6). Until then, a docs-only PR has no gate beyond the link check in its own description.

If several worktrees lint at once, golangci-lint can fail on its lock. rex's fix applies: run it by hand with `--allow-parallel-runners`.

## 4. Conventions that matter

- **Conventional Commits:** `type(scope): summary` (see CONTRIBUTING.md).
- **Signed commits:** retry once if signing fails, then stop and ask. Never bypass it (no `--no-gpg-sign`, no config change).
- **Independent review:** every PR gets a review from a separate agent or person before merge. Do not review your own PR and merge it.
- **TDD:** a failing test first, then the code. Bug fixes come with a test that fails without the fix.
- **CHANGELOG:** user-visible changes get an entry under `[Unreleased]`.
- **Errors are interface:** every new error has an M-code, a class, a `help:` line, an explain page and a golden test ([../spec/29-errors.md](../spec/29-errors.md#291-rules-for-every-error)).
- **Hands-off:** nothing in mill waits on a person. No approve, reply or input intents, ever ([AGENTS.md](AGENTS.md#never)).
- **Synthetic data only:** never paste real run output, names, emails, tokens or personal paths into commits, PRs, fixtures or docs.
- **Windows:** expect test-only path bugs (`HOME` vs `USERPROFILE`, illegal filename characters, `t.TempDir()` cleanup while a child still runs). rex hit all three.

## 5. In flight

| Work | Owner | Status | Rule for you |
|------|-------|--------|--------------|
| Spec split into `docs/spec/*.md` | done | 2026-11-11 | Edit the section files; `spec.md` is a pointer |
| Decisions applied to spec (v2.1) | done | 2026-11-11 | The spec is the contract again; plans follow it |
| Wizard + command line merged into spec (v2.2) | done | 2026-11-12 | Plans keep their spec patches as history only; the spec wins |
| Editor plan `docs/plans/editor.md` | accepted | decisions decided | Follow it for editor work (E0–E7) |
| Backend plan `docs/plans/backend/` | accepted | decisions decided | Follow it for backend work (M0–M11) |
| Backend layered refinement (`layers.md`, `references.md`, topic files) | accepted | 2026-11-12; D31–D41 decided (ADR-054) | Read `layers.md` before writing any package |
| Mockups `mockups/` | done | v2 matches v2.2 (2026-11-12) | Read only; v1 is frozen |
| M0 weekend prototype ([../plans/backend/M0-weekend-prototype.md](../plans/backend/M0-weekend-prototype.md)) | branch `feat/M0-weekend-prototype` | Tasks 1–10 done; first real run of `nightly-vuln-sweep-lite` passed 2026-11-13. Task 11 (3 nightly cron runs, `m0-findings.md`, PR) open | M1 branches stack on this one until it merges. Collect findings for `m0-findings.md` as you go |
| M1 engine core ([../plans/backend/M1-engine-core.md](../plans/backend/M1-engine-core.md)) | branch `feat/M1a-errors` | Slices A (errors), B (parts), C (engine), D (reliability) and E (agents and settings, 2026-12-06; E-3 to E-5 not yet committed) built, `make check` green on each, PRs not opened. Next: code review and commit of slice E, then slice F | Errors are built with `errs.New`/`errs.Wrap` only; a new code needs a registry line, an explain page and a golden sample or `make errors-check` fails. A new part is a `partproto.Batch` or `Each` function, registered in `surface/cli/local`, and must pass `conformance.Run`. Only the run actor (`engine/actor.go`) writes events and item files; an engine test runs through `runEngine`, which checks replay equals live state and that every slot was released |

## 6. Next milestone: M0, the weekend prototype

From [spec §28](../spec/28-roadmap.md#28-roadmap), detailed as M0 in [../plans/backend/milestones.md](../plans/backend/milestones.md):

- No daemon. A single `mill run <file.mill.yaml> [--input k=v]... [--stdin]`.
- Parse a YAML subset (`mill`, `name`, `inputs`, `nodes` with `uses`, `with`, `in`, `outputs`), infer edges (every reference orders; input from `in:` or the primary upstream, spec §7.4), topological sort, run nodes in order.
- Parts: `sh` (`io: plain|text`), headless `agent` (`claude`, `codex`, `echo`), `stdout`.
- `${{ }}` CEL for `inputs`, `item`, `items`, `nodes.x.item(s)`.
- JSONL items between steps; a run dir with `events.jsonl`, `items/`, `logs/`.
- Outputs as JSONL on stdout, progress on stderr, exit 0 or 1.

**Done when** `mill run hello.mill.yaml --json | jq .greeting` works and the first dogfood pipeline, **`nightly-vuln-sweep`** (lite: `sh` scanners → headless agent triage → markdown report), runs nightly from the user's OS crontab. `morning-brief` follows in M1, `issue-to-pr` around M4. M0 writes small versions of the real packages (`pipeline`, `expr`, `engine`, `store`), not throwaway code.

The three pre-M0 confirmations are answered (2026-11-11):

| Question | Answer |
|----------|--------|
| Package layout | The backend plan's ([../plans/backend/architecture.md](../plans/backend/architecture.md) §2), now spec §27.4 and [../STRUCTURE.md](../STRUCTURE.md). Module docs give it as the primary path. Layers and import rules: [../plans/backend/layers.md](../plans/backend/layers.md) (D31–D33 propose small moves) |
| Go version | Go 1.27, `toolchain go1.27.4` (D28) |
| Module path | `github.com/TristanBietsch/mill` |

Code copied from rex gets a header naming the rex commit and path it came from (ADR-026).

## 7. How to pick up work

1. Ask the user which task, or take the next unstarted task in the current plan. **1.0 scope and order are in [../plans/headless-1.0.md](../plans/headless-1.0.md)** (headless: no TUI, gateway or plugins). Work outside that file needs the user's answer first.
2. Read the plan, its Decisions table and the spec sections it cites. If the plan and spec disagree, the spec wins unless the plan's decision was accepted.
3. Follow [WORKFLOWS.md](WORKFLOWS.md): worktree → TDD → gate → independent review → PR.
4. If a task has no plan and is bigger than one small commit, write the plan first ([../plans/README.md](../plans/README.md)) and get it reviewed.
5. Update this file's §2 and §5 when you finish something that changes the state.

## 8. Doc debt

- User docs under `docs/*.md` are stubs that point to the spec. Write each when its feature ships.
- Module doc file names still use the spec v2 package names (`sched.md` is `engine`); rename them and add docs for the new packages (`core`, `errs`, `partproto`, `schema` …) as their code lands.
- Module docs under `modules/` describe planned packages. Once code exists, rewrite each from the source (rex's module doc shape: Path, Depends on, Entry points, Purpose, Public surface, Invariants, Gotchas).
