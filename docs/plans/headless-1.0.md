# Headless 1.0: the plan to finish mill

Status: draft. Date: 2026-11-13.
Spec: [§28 roadmap](../spec/28-roadmap.md#28-roadmap), [§26 examples](../spec/26-examples.md), [§17 CLI](../spec/17-cli.md). Builds on [backend/milestones.md](backend/milestones.md); it does not replace it. It says which milestones make 1.0, what is cut from each, and in what order they are built.

## 1. Finish line

Decided by the user on 2026-11-13 (D1): **mill 1.0 is headless.** No TUI, no gateway, no plugins.

mill 1.0 is done when all four are true:

1. `brew install tristanbietsch/tap/mill` installs `mill` and `milld` on macOS and Linux.
2. The three dogfood pipelines (`nightly-vuln-sweep`, `morning-brief`, `issue-to-pr`) run on mill's own triggers for 7 days in a row with no manual step, and survive a reboot.
3. A new user can follow `docs/quickstart.md` from install to a scheduled pipeline in under 10 minutes.
4. `make check` is green on macOS and Linux, and the user docs for every shipped command are written (no stubs for shipped features).

## 2. Scope

| In 1.0 | Milestone | Size after cuts |
|---|---|---|
| Weekend prototype (finish the dogfood, merge) | M0 | 1 day of work, 3 nights of cron |
| Real engine, `--local`, errors, config | M1 | 10 days |
| Mermaid pipelines: `.mmd` + Lua node specs, `validate`, `fmt`, `render`, live run diagram (D6, [mermaid.md](backend/mermaid.md)) | MM | 16 days |
| Daemon, recovery, index, run commands, Lua config with reload (D6, mermaid.md Q1) | M2 | 11 days |
| Code parts, worktrees, secrets, trust | M3 | 8 days |
| cron, poll and manual triggers, MCP client | M4 | 8 days |
| The CLI commands a daily user needs | M5-lite | 4 days |
| Release: Homebrew tap, daemon at login, docs, soak | R (new) | 3 days of work, 7 days of soak |

Total: about **61 focused days** (44 before D6). The two week-long soaks (M3 exit, 1.0 exit) run while the next work is built, so they add little calendar time.

| Out of 1.0 (moves to 1.x, order decided after 1.0) | Was in |
|---|---|
| The whole TUI: splash, board, `:` command line, wizard, editor, settings pages | spec v0.2, v0.3; `editor.md`, `wizard.md`, `command-line.md` |
| PTY runner, attach, drafter backend | M6 |
| Gateway, webhook, fswatch, git-hook triggers, stream mode, otel/prometheus sinks | M7 |
| Generic `loop`, `agent.fanout`, `agent.judge`, cache, retention and GC | M8 |
| Plugins, Lua parts, SDKs, import/export bundles, container and ssh runners | M9 |
| n8n interop, remote runners, relay, run viewer | M10 |
| Windows parity, cgroups, signatures, WASM parts | M11 |

The accepted plans for the cut work stay accepted. They are parked, not dropped.

### Cuts inside the 1.0 milestones

The rule: **a feature is in 1.0 only if one of the three dogfood pipelines uses it, or a user cannot operate mill without it.** Each milestone's task plan applies the rule and lists the exact parts; these are the cuts already clear.

| Milestone | Cut to 1.x | Kept on purpose |
|---|---|---|
| M1 | Windows from the exit criteria (it still builds in CI, see D3); benchmarks beyond the ones `make check` gates; Lua config (E1, returns in M2 with `milld` reload) | The error system, settings from `MILL_*` variables, retries, budgets, cancel: all needed for unattended runs |
| M2 | Lua hooks in `milld` (`mill.on`); `mill watch` | Crash recovery, the index, `daemonctl` autostart, Lua config (`init.lua`) loaded and reloaded by `milld` |
| M3 | Any part the three pipelines do not call (decided in the M3 task plan against spec §7.5 and §26) | `git.worktree`, `agent.loop`, `gh.pr`, keychain secrets, project trust |
| M4 | `schedule.once`, the `run` trigger, list parts no pipeline uses | `cron` with `catch_up`, `poll` with dedupe, the MCP client, circuit breakers |
| M5-lite | Pipe expressions (`mill pipe`), the YAML edit commands (`node`, `edge`, `yamledit`; gone with ADR-057), `digest`, `cache`, `lua-types`, `mill mcp serve` | `ls`, `show`, `doctor`, `config`, `stats` (basic), `agent ls\|test`, `part ls\|info`, `trigger`, shell completion |

One thing is **pulled forward** from M11 into R: `mill daemon install` (launchd on macOS, systemd user unit on Linux). Without it the pipelines stop at the next reboot, and finish-line item 2 fails.

One thing 1.0 needs that M8 owned: disk use grows forever without retention. R ships a plain `mill prune --older-than 30d` (delete finished run directories by age). The full GC with grace and ordering stays in M8.

## 3. Order

```
M0 ──► M1 ──► MM ──┬──► M2 ──► M4 ──► M5-lite ──► R ──► 1.0
                   └──► M3 ───────┘
```

- **Critical path:** M0, M1, MM, M2, M4, M5-lite, R.
- **MM before M2** (D6). M2 freezes a run's pipeline files and hashes them; that design waits for the `.mmd` + `.lua` pair. M3 starts after MM too, so its pipelines are written in the new format.
- **M3 runs beside M2.** The code parts need the parts protocol from M1, not the daemon. They run in their own worktree with `--local`. M4 needs both.
- Each milestone gets a task plan (`backend/M<n>-<slug>.md`) written and reviewed before its first code, as M0 did. The task plan is written while the milestone before it is in review, so no day waits on a plan.

| Step | Start condition | Done when (short form; full exit criteria in [milestones.md](backend/milestones.md)) |
|---|---|---|
| M0 | now | 3 nightly cron runs logged, `m0-findings.md` written, PR merged |
| M1 | M0 merged; findings applied to the M1 task plan | Example suite passes with `--local` on macOS and Linux; `morning-brief-lite` in the crontab; budget and Ctrl-C tests green |
| MM | M1 merged | Every example is a `.mmd` + `.lua` pair; YAML parser deleted; `mill validate` passes them; `mill render` draws them at 80 columns; `mill run` shows live node states in the diagram |
| M2 | MM merged | `kill -9 milld` mid-run recovers; `mill run` behaves the same with and without `--local` |
| M3 | MM merged | `nightly-vuln-sweep` full form runs nightly for a week; `issue-to-pr` opens a draft PR on a sandbox repo |
| M4 | M2 and M3 merged | All three pipelines on mill's own triggers; the OS crontab is empty |
| M5-lite | M4 merged | Every kept command has golden tests and a written doc page |
| R | M5-lite merged | Finish line §1, all four items |

## 4. Release work (R)

| Task | Notes |
|---|---|
| R-1 Release pipeline | GoReleaser, copied from rex and trimmed: macOS and Linux, amd64 and arm64, checksums. Tag `v1.0.0`, signed |
| R-2 Homebrew tap | Own tap, formula `mill`, installed by its full name `tristanbietsch/tap/mill` so it does not clash with homebrew-core's `mill` (the Scala build tool; spec open question 12). The README says so in the install line |
| R-3 `mill daemon install\|uninstall` | launchd agent and systemd user unit; `mill doctor` checks it |
| R-4 `mill prune --older-than` | Age-based delete of finished runs; never touches a live run |
| R-5 User docs | Rewrite the stubs for what shipped: `quickstart`, `cli`, `pipeline-format`, `triggers`, `agents`, `settings`, `security`. Stubs for cut features say "planned, not in 1.0" |
| R-6 Soak | 7 days, three pipelines, one forced reboot, one forced `kill -9 milld`. Findings in `docs/plans/r-findings.md` |
| R-7 Spec and roadmap | Apply D2: mark the 1.0 line in spec §28 |

## 5. Risks

| Risk | What we do |
|---|---|
| Scope returns through the spec. The spec describes far more than 1.0, and every agent reads the spec first | HANDOFF says 1.0 scope is this file. A feature not listed here needs a row in §6 and the user's answer before any code |
| M1 and M2 are the two largest steps and nothing ships until both land | M0 already runs nightly; M1 keeps it running through `--local`. The user has a working tool at every step |
| The week-long soaks find bugs late | Start each pipeline on real triggers the day its milestone merges, not at the end. R-6 is then a confirmation, not a first test |
| Agent CLI changes (`claude` flags, output format) break headless parsing | The `echo` agent keeps tests hermetic; `mill agent test` and `mill doctor` report a broken agent in one line |
| No retention until R | Run directories are small text; `mill doctor` reports store size from M5-lite on |

## 6. Decisions

| # | Decision | Default (recommended first) | Alternatives | Answer |
|---|---|---|---|---|
| D1 | What "finished" means | Headless 1.0: M0–M4, M5-lite, release | Local complete with TUI (about 110 days); full spec (150+ days) | **Headless 1.0** (user, 2026-11-13) |
| D2 | Spec §28 | Add one line: "1.0 = v0 + the trigger and CLI subset in `docs/plans/headless-1.0.md`"; phases v0.2 onward become 1.x | Leave the spec as is and let this plan carry the scope alone | **Add the line** (user, 2026-12-06) |
| D3 | Windows in 1.0 | Build and unit-test in CI, not in exit criteria, not released | Keep tier-2 exit criteria as in M1 (adds about 3 days across M1–M3) | **Build and unit-test in CI, not in exit criteria, not released** (user, 2026-12-06) |
| D4 | Pipe expressions (`mill pipe`) | Cut to 1.x; `mill run --stdin` already makes mill a filter | Keep in M5-lite (adds about 3 days, a parser and a fuzz target) | **Cut to 1.x** (user, 2026-12-06) |
| D5 | First 1.x step after 1.0 | Decide after two weeks of real use; candidates are the board (v0.2) and webhooks (M7) | Fix it now | |
| D6 | Mermaid pipelines (owner brief, 2026-12-06) | The `.mmd` format, Lua node specs, validator, `fmt`, `render` and the live run diagram in 1.0, as milestone MM after M1 merges and before M2 is coded; the full-screen TUI stays 1.x | Format and validator in 1.0, renderer and live view in 1.x; everything in 1.x and ship 1.0 on YAML | **In 1.0, MM before M2** (owner, 2026-12-06) |

D2–D4 are proposals. The plan assumes the defaults; none blocks M0 or the M1 task plan.

## 7. Next three actions

1. **User:** install the crontab line (see `examples/README.md`, with the `mill-M0` path) so the three M0 nights start.
2. **Agent:** write `backend/M1-engine-core.md` now, with the cuts in §2, and send it to an independent review.
3. **Agent:** after night 3, finish `m0-findings.md`, fold the findings into the M1 plan, open the M0 PR.
