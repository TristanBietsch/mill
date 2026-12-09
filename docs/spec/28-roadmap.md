## 28. Roadmap

| Phase | Scope | Done when |
|---|---|---|
| **v0: engine** | Go module and release pipeline; the error system (codes, classes, human and JSON formats, `mill explain`) from the first command; the pipeline format (Mermaid `.mmd` plus a Lua node-spec file, §7) with `mill validate`, `mill fmt` and `mill render` (Unicode diagram, 80 columns, live node states during `mill run`); Lua config (`init.lua`, `mill.setup`, `mill.agent`, layered loading) with `milld` in M2; `milld` with scheduler, run store and parts protocol (internal); parts `sh`, `exec`, `check`, data parts, `if`, `assert`, `handoff`, `agent`, `git.worktree`; CLI `run`, `runs`, `logs`, `wait`, `items`, `rerun`; mill as a stdin/stdout filter. | A pipeline runs end to end from the CLI and pipes cleanly into `jq`. |
| **v0.1: CLI and pipe** | Full headless CLI (§17.5–17.12): `--local`, `watch`, `show --outline`, `mill new`, `mill edit` (`$EDITOR`, render on quit), `mill import` and `mill export` of the `.mmd` + `.lua` pair, `refs`, `validate --fix`, `estimate`, `attach` (view-only), `--dry-run`, `status`/`prompt`, completion. Pipe expressions (`mill pipe`, `--save`; 1.x, after 1.0), `--each`, `mill events`, exit codes complete. | A pipeline can be built, run, inspected and re-run end to end without the TUI, and the one-liners in §26 work. |
| **v0.2: see it** | The boot splash (§18.13), the board (sections, five-thing rows, `v` detailed view, conditional columns, narrow-terminal rules), the `:` command line (`:run`, `:pipe`, completion, history), run popup with inline timeline and log, view-only agent screens, settings, sounds, screensaver, `:stats`. | You can tell what's wrong, what's running and what happened from the board alone, and follow a run from trigger to result. |
| **v0.3: view it** | The pipeline view (§18.7): the same diagram as `mill render` inside the TUI, read-only, live node states, validation problems on the nodes, and a key that opens `$EDITOR` and re-renders when the editor exits (the editor owns the terminal while it runs); `:plugins`. The canvas editor and the wizard's drafter are dropped (ADR-057): pipelines are written as Mermaid text. | best-of-3, issue-to-pr and nightly-sweep each read correctly in the pipeline view at 80 columns, and editing one in `$EDITOR` shows the change when the editor exits. |
| **v0.4: triggers** | cron, webhook (gateway), fswatch, git hooks, poll, run-to-run, `stream` mode. cron, poll, run-to-run and the MCP client come first, so the dogfood pipelines move off OS cron early. | The nightly sweep runs unattended for a week. |
| **v0.5: plugins** | Public parts protocol v1, Lua parts, Go/TS/Python SDKs, plugin format and manifest, `mill plugin` commands, `mill import` / `mill export` bundles (several pipelines with their plugins), lockfile with SHA-256 hashes, the GitHub registry index (signatures wait for the hosted registry), permissions, MCP server, OpenAPI plugins, container and SSH runners. The MCP client arrives earlier, with the first triggers. | A Linear plugin written by someone else installs pinned, and a pipeline exported on one machine imports and runs on another. |
| **v0.6: interop** | n8n import/export, `n8n.call`/`zapier.call` with callbacks, exports to GitHub Actions, `external` runner adapters. | A real n8n workflow imports and runs. |
| **v1: hosted** | Relay, remote runners, run viewer, registry, shared history. | A GitHub webhook runs a pipeline on a VPS while the laptop is closed. |

**1.0** = v0 + the trigger and CLI subset in `docs/plans/headless-1.0.md`; phases v0.2 onward become 1.x. The Mermaid format, `mill validate`, `mill render` and the live run diagram are in 1.0 (headless-1.0 D6, `docs/plans/backend/mermaid.md`).

**Weekend prototype:** skip the daemon. A single `mill run` that parses the pipeline file, runs `sh` and headless `agent` nodes in topological order, and pipes JSONL between them. That's enough to test the file format, the item model and the pipe ergonomics before building `milld`.

**Milestones.** v0 is too big to build in one go. The backend plan splits it, and the phases above, into milestones that each end in something runnable (`docs/plans/backend/milestones.md`): M0 the weekend prototype, M1 the engine with `--local`, M2 the daemon, M3 the code parts, M4 the first triggers and the MCP client, and so on. Generic `loop`, `agent.fanout` and `agent.judge` come after the code parts; `agent.loop` covers fix-until-green before that. Remote and external runners, SSH workspace sync, the relay, the hosted registry and signatures stay late: nothing before v0.5 depends on them.

**Platforms.** Windows is tier 2 through v0 (§27.1): built and unit-tested in CI, not released in 1.0, with terminal agents and the container runner best-effort until hardening.

**Dogfooding.** mill is used for real from the prototype on, triggered by OS cron (`mill run --local`) until mill has its own cron:

| Pipeline (§26) | First real run | Then |
|---|---|---|
| `nightly-vuln-sweep` | M0: OS cron runs a lite version (`sh` scanners → headless agent summary → report file) | M3 full form (fix in a worktree, checks, draft PR); M4 on mill's own cron |
| `morning-brief` | M1: OS cron, lite (`sh` + `curl` + headless agent → markdown file) | M4 full form on mill's cron (RSS, calendar and Slack over MCP) |
| `issue-to-pr` | M4: a `poll` trigger on labeled issues | M7 the GitHub webhook through the gateway |


---

[← spec index](index.md)
