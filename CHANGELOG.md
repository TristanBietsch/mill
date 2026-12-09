# Changelog

All notable changes to mill are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

No code yet; mill is at the spec stage. The first code entries arrive with the weekend prototype (`mill run` over `sh` and headless `agent` nodes).

### Added

- `mill explain <code>`: a page for every error code, with `--list`, `--area` and `--json`.
- Errors print in one shape with a stable code, a did-you-mean when a name is close, and a next command. With `--json`, a failing command prints one `{"error":…}` object on stdout; a failed run's record carries the same object under `error`.

- Parts `exec`, `check`, `map`, `filter`, `if`, `assert`, `fail` and `noop`. `check` turns a command's exit code into a `true` or `false` branch without failing the run.
- Named output ports: `in: node.port` reads one branch. A node whose branch got no items is skipped, with everything that only reads from it.
- `examples/check-and-branch.mmd`.
- `check` refuses `${{ item… }}` in `with.sh` at compile time (`M3101`): item data in a shell script is injection. Use `argv` or the `exec` part.

- Steps that do not depend on each other run at the same time. `mode: each` runs a step once per item, `concurrency` at a time, with the results in input order.
- `when:` skips a step for the whole run; `on_error: continue` lets a run go on past a failed step; `needs:` orders steps without passing items.
- `examples/each-fanout.mmd`.

- `retry:` on a step (how often, how long to wait, for which failures); without it mill retries twice, and only failures that are safe to repeat. Each try is its own node-run.
- `timeout:` on a step (default 30 minutes, 2 hours for an agent): a step past its deadline is stopped and fails with `M4201`.
- `budget: {max_tokens}` and `mill run --budget-tokens`: a run over its token limit is stopped with `M4101` and exit code 9.
- `examples/retry-and-budget.mmd`.

- An agent's failures get a class and a code: rate limited (`M6201`), not signed in (`M6202`), provider unavailable (`M6203`), usage limit reached (`M6204`). A rate limit or outage of a read-only agent is retried by the default policy, waiting at least as long as the agent asked; a usage limit or a long reset fails at once with the reset time in the help.
- `agent: claude/<model>` takes any valid model name, passed as `--model=<name>`; a typo of a known alias gets a did-you-mean.
- `MILL_MAX_CONCURRENT_NODES` (default 16) and `MILL_MAX_CONCURRENT_AGENTS` (default 4) set how many steps and agent calls run at once. A bad value stops the run before it starts (`M8002`, exit 5); a misspelt `MILL_*` name close to one of them prints a warning.
- `examples/retry-rate-limit.mmd`.

- `mill run --local`: accepted and the same as `mill run` today (every run is in-process until the daemon arrives), so crontab lines written now keep their meaning later.
- `mill lint <file>... [--json] [--strict]`: checks a pipeline without running it, with the error a run would give. Positioned errors show a caret line under the bad token, in `mill run` too. A branch port nothing reads (an `if`'s `false`, a `check`'s `false`, an `assert`'s `else` with `else: route`) is warning `M3030`; a warning never changes the exit code unless `--strict` is given (exit 5).
- `examples/morning-brief-lite.mmd`: fetch two feeds, summarize them with an agent, append the summary to `~/notes/brief.md`. Feed text reaches the agent and the notes file only as data, never as shell syntax.
- `examples/budget-stop.mmd` and `examples/cancel.mmd`. Ctrl-C stops an agent's own child processes too, and never marks a step `failed`.
- The module builds for Windows; CI runs the unit tests that need no process there. Running steps on Windows is not supported yet (`proc: running commands is not supported on windows`).

- Pipelines are Mermaid diagrams. A pipeline is `<name>.mmd`, a Mermaid flowchart in the strict v1 subset of spec §7.4, plus `<name>.lua`, the spec of each node. Solid edges carry items (a label names the source's port), dotted edges only order, diamonds are branches, stadium nodes are the start and end. Anything outside the subset is an error with its line and column: `M2110` (malformed), `M2111` (outside v1) or `M2302` (newer format). A `.mmd` without its `.lua` is `M2130`. See `docs/pipeline-format.md` and `docs/quickstart.md`.
- The spec file loads in a data-only Lua sandbox: only `string`, `table` and `math`, at most 1,000,000 instructions, 32 MiB and 2 seconds. It returns `{ pipeline = {…}, nodes = {…} }` of plain data; a Lua error, a forbidden name (`os`, `io`, `require`, `load`, `dofile`, `debug`, …), a function in the result or a runaway loop fails with `M2120` and its line and column. Pattern matching, `math.random` and `tostring` of a table are refused.
- The checks of spec §7.8 give coded errors in whichever file is at fault: a node without a spec (`M3060`), a spec without a node (`M3061`), an unlabeled edge out of a diamond (`M3062`), a shape that does not match its part (`M3063`), a misused start or end (`M3064`), a subgraph, which validates but cannot run yet (`M3065`), an expression that reads a node that is not upstream (`M3067`), orphan (`M3022`) and unreachable (`M3024`) nodes, cycles (`M3020`), labels that are not ports (`M3011`) and parts that wait for a person (`M3206`). A node's `model` becomes its agent's `with.model`.
- `mill validate` (`mill lint` stays as an alias) takes pipeline names as well as files, and reads a diagram from stdin (`-`, or no file and a pipe or redirected file): alone, or with its spec through `--spec <file.lua>`. A port drawn to an end node counts as read for `M3030`.
- `mill render <pipeline|file|-> [--width N] [--no-color]`: the diagram as box-drawing text, top to bottom or left to right, fitted to the terminal's width (else `$COLUMNS`, else 80) by narrowing cards, wrapping labels and tightening gaps. On a terminal, a diagram bigger than the screen opens in a viewport on the alternate screen (arrows or `hjkl` pan, `q` quits); piped, it prints whole with a note on stderr. The same file at the same width always prints the same text.
- `mill fmt [-w] <file|->`: the diagram in canonical form; `-w` rewrites the file through a temp file and a rename.
- `mill new <name> [--scope project|user]`: a template pair that passes validate, in `.mill/pipelines/` or `~/.config/mill/pipelines/`. A name that is not kebab-case is `M1210`; a taken one is `M2205`.
- `mill edit <pipeline> [--spec]`: `$VISUAL` or `$EDITOR` on the diagram (or the spec); when the editor exits, if you saved, the diagram and its problems are drawn on stderr. Nothing is drawn while the editor runs, so a full-screen editor keeps its screen. An editor that cannot start or fails is `M1313` (exit 1). Ctrl-C goes to the editor.
- `mill import <file.mmd> [--spec f.lua] [--scope …]` validates a pair and copies it into the pipelines directory, the diagram in canonical form; `mill export <pipeline> [--dir d]` writes a pair out. Neither overwrites a file or writes through a symlink.
- `mill run` on a terminal draws the diagram on stderr and repaints each node as it queues, works, retries, finishes, fails or is skipped, with mill's glyphs (`○ ⠋ ↻ ✓ ✗ –`) and rex's colors; `NO_COLOR`, `--no-color` and `TERM=dumb` drop the colors, `CLICOLOR_FORCE=1` forces them. Progress lines print above the diagram, a resize lays it out again, and a diagram taller than the terminal shows its top rows with a note. Items stay on stdout; with stderr not a terminal there is no diagram.
- `mill run <name>` finds a pipeline by name like the other commands; `mill run -` is refused, since stdin carries items.
- `examples/demo.mmd`: a start, a branch and an end, to watch the live diagram.
- `mill new <name> --from template:<id>` starts from a built-in template (`blank`, `branch`); `--from pipeline:<p>` starts from a copy of a pipeline, which must pass validate.
- `mill validate --fix` applies safe fixes in place: a typo in a spec key, a part name, or a node or input in an expression, when it has exactly one close match. Each fix is printed on stderr. `--code Mxxxx` and `--node n` limit it to one code or one node. `M3001` now suggests the close keys.
- `mill render <run>` draws the diagram a run used with each node's state, given the run id or a unique prefix of at least 4 characters (`--store` picks the store). Every run now keeps a copy of its `.mmd` and `.lua` in `runs/<id>/pipeline/`.
- `--help` and `-h` on every command, `mill --help`, and `mill help <command>`.

### Removed

- YAML pipelines (`*.mill.yaml`), with `in:`/`needs:` and input inference: edges are drawn in the diagram. `M2101` (YAML parse error) and `M3021` (ambiguous input) are retired and never reused; `mill explain` says so. Every example is now a `.mmd` + `.lua` pair.

### Changed

- A start node's successor that also has other edges in is skipped, like any node, when all of those inputs are skipped; the start only adds the run's items.
- A setting with a value mill can't use (`mode`, `concurrency`, `model`, `on_error`, `retry`, `timeout`, `budget`) is now `M3004` "invalid setting value". It was `M3201`, which spec §7.8 keeps for an agent pipeline with no `budget`; that check is not built yet.

- claude runs with `--tools Read,Grep,Glob --strict-mcp-config --restricted`: only tools that read, no MCP servers, and no user, project or local settings files (so no hooks or plugins). A pipeline that needs claude to write files cannot do it in 1.0.
- claude's token count includes cached input tokens, so `budget.max_tokens` sees what a call really used.
- A failed agent call's tokens count toward the run's usage and budget.

- `nightly-vuln-sweep-lite` no longer calls the agent when the scan finds nothing.
- The first failed step cancels the steps still running. Steps that never ran because of it are recorded as skipped.
- An output that reads a step that produced nothing is `null` instead of failing the run.
- The run's event log has new event types (`NodeExpanded`, `NodeRunCreated`, `NodeRunSkipped`); a failed run's `RunFinished` carries the error object instead of a text reason.

- A value passed to a `type: string` input stays the text that was typed (`--input test=true` is the text `true`).
- Node ids may have letters, digits, `-` and `_`; a dot is refused.

- Exit codes follow the error class (spec §17.2): a missing pipeline file exits 2, bad arguments and compile errors exit 5, a failed run exits 1.

- docs: spec v2.3 (2026-11-12; ADR-055): settings, help and the new-pipeline wizard become full-screen pages following rex v2 (shared page frame, two panes, inspector and cross-section search in settings, help groups at full height with a filter, a step rail and graph preview for new pipeline); rules 1 and 10 rewritten; rex proposals that would change decided behavior are open questions 13–21.
- docs: spec v2.2 (2026-11-12; ADR-045 to ADR-053): four-step new-pipeline wizard (start › shape › run › review, name last, dry run then edit, modal `hjkl`/`i`/`esc` keys, file import with type detection, duplicates start manual, n8n waits become handoffs), a local-LLM drafter through Ollama configured in `:settings` (`drafter.*`), and one nvim-style `:` command line on the last row of every screen (`/` is search only; the `λ` prompt is replaced by `:run` and `:pipe`; a pending confirm swallows `:`). New plans: `docs/plans/wizard.md`, `docs/plans/command-line.md`.
- docs: spec v2.1 applies the 2026-11-11 decisions (backend D1–D30, editor 1–30, spec issues S1–S31; ADR-024 to ADR-044): primary-upstream edges (`M3021`, unreachable moved to `M3024`), fresh clones disarmed until `mill trust .`, built-in part ids win, allowlisted step environment, default retries as new attempts, dry runs that run `sh`/`exec` and stub agents, crash semantics for `mill daemon stop`, GitHub registry index with SHA-256 hashes, board placement for crashed/cancelled/untrusted pipelines, backend package layout, Go 1.27, module `github.com/TristanBietsch/mill`, Homebrew tap `tristanbietsch/tap/mill`, MIT `LICENSE`, and one-page `docs/design.md` and `docs/tech.md`.

### Fixed

- A step that reads a batch step's items one by one (`mode: each` after a step with N inputs) no longer stalls the run: finding each item's ancestors cost N lookups per item, N² in all (6 s for 10,000 items); it is now done once per step.
- Runs with thousands of node-runs no longer slow down per event: the run state was copied on every event and the scheduler sorted and scanned every waiting node-run on every grant. A run of 10,000 items through two `each` steps took 61 s and now takes 6 s.
- A step that leaves a background process behind (`(sleep 300 &); echo '{"ok":1}'`) no longer fails with "cannot start": when the step exits, mill kills what is left in its process group.
- Errors no longer quote a step's or an agent's output (a non-JSON line, stderr, unparseable agent output), which could hold secrets. They name the node-run's log file instead. A known agent failure keeps the one matched line, cut to 200 bytes.
- A step or agent that prints more than 64 MiB fails with `M5201` instead of using up memory.
- A read-only or full `--store` directory fails with `M2003` and the path, not `M0001` "a bug in mill".
- The `check` part no longer races when it writes stdout and stderr into its output.
- A cancel that arrives after every step has finished no longer marks the run cancelled.
- An output that reads a step with no items and another step that has items no longer turns a real expression error into `null`; only an output whose steps all have no items is `null`.
- The `run_budget` and `examples` testscripts put a guard `claude` that exits 99 first on `PATH`, so a test can never run the real claude.
