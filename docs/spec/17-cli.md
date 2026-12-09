## 17. CLI reference

### 17.1 Commands

```
mill                                   # TUI (1.x)
mill pipe '<expr>' [--save name] [--dry-run] [--stdin] [--each]   (1.x)

mill new <name> [--from template:<id>|pipeline:<p>] [--scope project|user]  # writes <name>.mmd + <name>.lua (§17.8)
mill ls [--filter expr] [--group by] [--sort by] [--json]
mill show <pipeline> [--outline]
mill render <pipeline|file|-> [--width N] [--no-color]   # the diagram as box-drawing text (§17.7)
mill render <run> [--width N] [--no-color] [--store dir]   # the run's diagram with its node states
mill validate <pipeline|file|->... [--spec <file>] [--json] [--strict] [--fix] [--code Mxxxx --node n]
                                       # alias: mill lint · --fix: safe fixes only · --spec: the spec file to use
                                       # no argument reads a piped diagram, else M1308; the first error per file
mill fmt [-w] <file|->                 # canonical form (§7.6); -w rewrites the file
mill edit <pipeline> [--spec]          # $EDITOR on the .mmd (--spec: the .lua); renders when you quit
mill import <file.mmd> [--spec <file.lua>] [--scope project|user]   # validate, then copy the pair in
mill export <pipeline> [--dir d]       # write the pair
mill estimate <pipeline> [--json]      # cost and time per node and per run
mill refs <pipeline>/<node>            # every spec field, output and edge that uses a node

mill watch [<run>|--all] [--json]      # line-per-event live view, no screen control
mill prompt [--format f]               # tiny status segment for PS1 / tmux / starship

mill run <pipeline|file> [--input k=v]... [--stdin] [--each] [--text]
                    [--wait|--detach] [--budget-tokens n] [--priority n] [--json]
                    [--local] [--dry-run]   # pipeline never from stdin; live diagram on stderr on a TTY
mill runs [--pipeline p] [--state s] [--since 24h] [--store dir] [--json]
mill status [--json]                   # one-line summary; exit 1 if any pipeline's latest run failed or crashed
mill logs <run>[/<node>] [-f] [-n lines] [--raw]
mill items <run>/<node> [--port p] [--json]
mill wait <run> [--until state] [--timeout d]
mill attach <run>/<node> [--no-replay]      # view-only
mill cancel <run> | mill rm <run> | mill prune [--older 30d] [--dry-run] [--yes]
mill rerun <run> [--from node] | mill replay <run> --node n

mill trigger ls | enable | disable | fire <pipeline> [trigger]
mill hooks install | uninstall         # git hooks for git triggers
mill events [--json]                   # stream daemon events

mill plugin add | ls | info | update | rm | search | sync [--frozen]
mill plugin new | dev | test | pack | publish
mill part ls | info <part>              # capabilities from all plugins
mill trust <file|dir> | mill lua-types # mill trust . arms a fresh clone's pipelines
mill agent ls | test <id> [--model m]  # check an agent CLI works
mill mcp ls                            # configured MCP servers and their tools
mill mcp serve                         # run mill as an MCP server (stdio)

mill secrets set | ls | rm | test
mill cache ls | clear
mill config list | get | set | reset | edit
mill daemon start | stop [--drain] | status | restart [--drain] | logs [-f]   # stop: live node-runs crash (§15.7)
mill stats [--since 30d] [--json] | mill digest [--date d]
mill setup | doctor | update | uninstall
mill completion bash|zsh|fish
```

`import` and `export` in 1.0 move a `.mmd` + `.lua` pair and nothing else. Bundles (`.millpkg`), gists, n8n and GitHub Actions export stay in 1.x (M9, v0.6) and are not specified here (§9.9, §9.10, §23.3).

### 17.2 Exit codes

Exit codes follow the error class (§29.6), so scripts can branch on them without parsing messages.

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Generic error, or the run failed, crashed or was cancelled (except for a budget); `mill status` when any pipeline's latest run is `failed` or `crashed`; `mill doctor` when a check fails |
| 2 | Selector not found |
| 3 | Ambiguous selector |
| 4 | Daemon unreachable |
| 5 | Invalid arguments or validation failure |
| 6 | Operation refused (policy, trust, confirmation required in a non-interactive shell) |
| 7 | Timed out (`mill wait`, `--timeout`) |
| 8 | Reserved |
| 9 | Budget exceeded: the run ended `cancelled` with reason `budget` |

A run's exit code comes from its state **and** its reason: `cancelled` with reason `budget` is 9, any other `cancelled` is 1.

### 17.3 Selectors

| Form | Example | Rule |
|---|---|---|
| Full id | `0b9e…` (32 hex characters) | Exact match |
| Pipeline and number | `issue-to-pr#42` | Run 42 of that pipeline |
| Latest | `issue-to-pr#last` | Most recent run |
| Short id | `0b9e` | Four or more hex digits, prefix match |
| Node | `issue-to-pr#42/build` | A node within a run; with `[n]` for a specific item in `each` mode |

### 17.4 Conventions

- Every listing command accepts `--json`. Human tables are for people; JSON is the stable interface.
- Destructive commands ask for confirmation in a terminal and require `--yes` otherwise (exit 6 without it).
- `--dry-run` is available on every command that changes state.

### 17.5 Working without the TUI

`mill` with no arguments opens the TUI. Every subcommand is a plain CLI tool that does one thing, prints, and exits. The CLI isn't a fallback: it's a complete product on its own, for SSH sessions, CI, cron, tmux panes, scripts, agents, and people who'd rather type. Anything you can do in the TUI, you can do here.

Each TUI screen has a CLI equivalent:

| TUI | CLI |
|---|---|
| Board | `mill ls` (`--filter`, `--group`, `--sort`, `--view`), `mill status` |
| Run popup | `mill render <run>`, `mill watch <run>`, `mill items <run>/<node>` |
| Log (in the run popup) | `mill logs <run> [-f] [--node n]` |
| Agent screen | `mill attach <run>/<node>` (view-only) |
| Pipeline view | `mill render <p>`, `mill edit <p>`, `mill validate <p>`, `mill show <p> --outline`, `mill refs`, `mill estimate` |
| New pipeline page | `mill new <name> [--from template:<id>|pipeline:<p>]`, `mill import <file.mmd>` |
| `:run`, `:pipe` | `mill run <p> --input k=v`, `mill pipe '…'` |
| `:` commands | Each lists its CLI in `:help commands` |
| Plugins | `mill plugin ls`, `mill part ls`, `mill agent ls`, `mill mcp ls` |
| Settings page | `mill config list`, `get`, `set`, `reset` (the inspector shows each row's `mill config set <id>`) |
| Help page | `mill <command> --help`, `mill explain <code>` (§29.5) |
| Stats | `mill stats` |

### 17.6 Output modes

| Mode | When | What you get |
|---|---|---|
| **Pretty** | stdout is a terminal | Aligned tables, color, state glyphs (`✓ ✗ ◈ ◌ ⠋`) |
| **Plain** | not a terminal, `--plain`, `--no-color`, `NO_COLOR` set and not empty, or `TERM=dumb` | Same columns, no color. Glyphs replaced by words if `MILL_ASCII=1`. |
| **JSON** | `--json` | One JSON document. The stable interface for scripts. |
| **JSONL** | `--json` on streaming commands (`watch`, `events`, `logs -f`, `run --each`) | One object per line, flushed immediately |

`CLICOLOR_FORCE=1` forces color when the stream is not a terminal (`less -R`). stdout and stderr decide on their own, so a redirected stream never gets ANSI codes. The colors are rex's state colors (§18.1 rule 8).

Table rules: column order is stable and new columns are only ever added on the right, so `cut` and `awk` scripts keep working. `--fields id,state,cost` picks columns. Times are relative in pretty mode (`12m ago`) and RFC 3339 in plain and JSON modes.

### 17.7 What the commands print

All examples use synthetic data.

**`mill ls`**
```
NAME            TRIGGER             LAST RUN         NEXT       RUNS
issue-to-pr     webhook /github     ✓ done   41m     -          42
nightly-sweep   cron 0 3 * * *      ✗ failed 9h      in 14h     118
morning-brief   cron 30 7 * * 1-5   ✓ done   4h      tomorrow   63
best-of-3       manual              - never          -          0
```

**`mill runs`**
```
RUN                 STATE         NODES   TOKENS   COST    STARTED    DURATION
nightly-sweep#118   ✗ failed      3/5     95K      $0.31   9h ago     6m
issue-to-pr#42      ↻ retrying    4/9     812K     $4.10   12m ago    12m
inbox-triage#913    ⠋ working     2/4     3K       $0.01   12s ago    12s
morning-brief#63    ✓ done        5/5     40K      $0.08   4h ago     48s
```

**`mill status`**: one line, fast, made for prompts and scripts. Exits 1 if any pipeline's latest run failed or crashed.
```
≋ 1 failed · 1 retrying · 1 working · 14 done today · $6.20 today
```

**`mill show issue-to-pr --outline`**
```
issue-to-pr · 9 nodes · webhook /github
⌁ webhook /github
└─ ⑂ ws          git.worktree
   └─ ◆ plan         agent claude/opus
      └─ ⊢ scope        assert risk != high, ≤ 8 files
         ├─ ↻ build        agent.loop claude/sonnet · until make check
         │  └─ ◇ review       agent.review codex
         │     └─ ⇡ pr           gh.pr draft (when approved)
         │        └─ ◎ ping         mcp:slack/send_message
         └─ ↪ hand-back    handoff gh.comment (else)
```
Joins get a `◀ joins: a, b` note on the merging node.

**`mill render issue-to-pr`**: the diagram as Unicode box-drawing text, drawn by the renderer in §18.7: a layered layout in the file's direction (`TD` or `LR`), nodes as cards, edges with their port labels. The source already is Mermaid, so there is no SVG or Mermaid output and no browser.

- **Width.** `--width N` (20 or more), else the terminal's width, else `$COLUMNS`, else 80.
- **Big graphs.** On a terminal, a diagram wider or taller than the screen opens in a viewport: arrow keys or `h j k l` pan, `q` or `esc` quits. When stdout is not a terminal, it prints the whole diagram and one line on stderr (`render: 132 columns, wider than 80`).
- **Input.** A pipeline name, a `.mmd` file, or `-` for stdin (§14.5).
- **A run.** `mill render issue-to-pr#42` draws the diagram with each node's state from that run (glyph and color, §18.1 rule 8), as it was when the command ran.
- **Deterministic.** The same file at the same width always prints the same text, so it can go in a PR comment, a README or a CI log.

**`mill run issue-to-pr`** on a terminal draws the same diagram on stderr and repaints it as node states change: queued, working, done, failed, retrying, skipped. Items still go to stdout as JSONL. When stderr is not a terminal, there is no diagram (§14.1).

**`mill watch issue-to-pr#42`**: a live view that only appends lines and never redraws the screen, so it works in CI logs, `tee`, tmux panes and slow SSH connections.
```
12:04:01  issue-to-pr#42  ws        ✓ done        0.8s
12:09:40  issue-to-pr#42  plan      ✓ done        5m38s   210K tk   $0.94
12:09:40  issue-to-pr#42  scope     ✓ done        risk medium · 3 files
12:11:02  issue-to-pr#42  build     ↻ retrying    rate limited · next try in 40s (2 of 3)
```
`mill watch --all` follows every run. `--json` emits the same as JSONL.

### 17.8 Building and editing pipelines from the CLI

A pipeline is two text files (§7): the `.mmd` diagram and the `.lua` spec. You edit them in `$EDITOR`. No command edits a pipeline for you, and there is no graph editor.

```sh
mill new triage                      # .mill/pipelines/triage.mmd + triage.lua, from a template
mill edit triage                     # $EDITOR on triage.mmd; the diagram renders when you quit
mill edit triage --spec              # $EDITOR on triage.lua
mill fmt -w .mill/pipelines/triage.mmd
mill validate triage && mill render triage
```

- **`mill new <name>`** writes a pair that passes `mill validate` (a blank one-node pair, a template with `--from template:<id>`, or a copy of a pipeline with `--from pipeline:<p>`, whose triggers start as `manual`), into the project's pipelines directory (or the user's with `--scope user`, §7.1). It refuses a name that isn't kebab-case (`M1210`) or is taken (`M2205`). There is no wizard and no LLM drafting.
- **`mill edit <pipeline>`** opens `$EDITOR` on the `.mmd` (`--spec`: the `.lua`). mill draws nothing while the editor runs, because a full-screen editor owns the terminal. When the editor exits, if either file's modification time changed, mill renders the diagram on stderr with the codes of any problems (§7.8) under it. No file-watching library is involved. An editor that cannot start or exits with an error is `M1313` (exit 1); a save made before that stays on disk.
- **`mill fmt`** prints the `.mmd` in canonical form (§7.6); `-w` rewrites the file. It never touches the `.lua`.
- **`mill import <file.mmd>`** validates the pair and copies it into the pipelines directory (`--scope`, default `project`). The spec is the `.lua` next to the `.mmd`, or `--spec <file.lua>`. A pair with validation errors, or a name that is taken (`M2205`), is refused and nothing is written. The `.mmd` is written through the canonical printer.
- **`mill export <pipeline>`** writes the pair to `--dir` (default: the current directory).
- **Read-only helpers:** `mill show <p> --outline` (§17.7), `mill refs <p>/<node>` (every spec field, output and edge that uses a node) and `mill estimate <p>` read a pipeline and change nothing.

### 17.9 Running and inspecting from the CLI

```sh
mill run issue-to-pr --input issue=@issue.json --detach   # prints: issue-to-pr#43
mill watch issue-to-pr#43                                  # follow along
mill logs issue-to-pr#43/build -f                          # one node's output
mill attach issue-to-pr#43/build                           # watch the agent's screen, view-only (Ctrl+] to leave)
mill items issue-to-pr#43/plan --json | jq .plan           # what a node produced
mill wait issue-to-pr#43 --until done --timeout 1h && mill items issue-to-pr#43/pr --json
mill rerun issue-to-pr#40 --from build                     # after fixing whatever made it fail
```

There are no approve or reply commands. Runs never wait on a person (§2).

### 17.10 No daemon: `--local`

`mill run <p> --local` runs a single pipeline in-process: no daemon, no socket, nothing left running afterward. The run is written to the normal run store, so `mill runs` and `mill logs` see it later.

- Supported: every node part, runner, budget, cache and the full stdin/stdout piping.
- Not supported: triggers (it's a one-shot run) and watching from another terminal.
- `--dry-run` runs the pipeline without side effects outside its workspaces:
  - `sh` and `exec` steps run for real (they build, test and check in workspaces), unless the node sets `destructive = true` (§7.3); then they report the command they would have run.
  - Agent nodes don't start the agent: they emit a stub item that matches their `output` schema, marked `dry_run: true`, so downstream expressions still evaluate. Nothing is spent.
  - `git.push`, `gh.*` and every other destructive part don't execute; they report what they would have done (`would open draft PR "fix: …" on acme/app`).
  - Steps see `MILL_DRY_RUN=1`.

  It's the way to test a pipeline change in CI before it can push, post or open anything.

This is the mode for CI jobs, containers and cron entries on machines that shouldn't run a daemon.

### 17.11 Shell and terminal integration

- **Prompt segment:** `mill prompt` prints `≋✗1` when one pipeline's latest run failed, and nothing otherwise. It reads a small status file `milld` rewrites on every change, so it never touches the socket and costs about a millisecond. Ready-made snippets for bash, zsh, fish, starship and tmux.
- **Completion:** `mill completion bash|zsh|fish` completes commands, flags, pipeline names, node ids, run selectors and part ids (dynamic values come from the status file and the index).
- **Notifications:** `milld` sends a desktop notification when a run fails (the `notify` setting), and `mill.on("run_updated", …)` hooks can send failures anywhere else.
- **Composability:** everything prints clean data on stdout and diagnostics on stderr, and exits with the codes in §17.2. Typical one-liners:

```sh
mill runs --state failed --since 24h --json | jq -r '.[].id' | xargs -n1 mill rerun
mill ls --json | jq -r '.[] | select(.last.state=="failed") | .name' | xargs -n1 mill trigger disable
watch -n 5 mill status
```

### 17.12 CI recipe

```sh
# check a pipeline change without side effects
mill validate && mill run docs-drift --local --dry-run --json > plan.json

# run it for real, no daemon
mill run docs-drift --local --budget-tokens 300k --json > result.json
case $? in
  0) echo "ok" ;;
  9) echo "budget exceeded" ; exit 1 ;;
  *) exit 1 ;;
esac
```

Secrets come from the CI environment through the `env` secrets backend. The run store can be uploaded as a build artifact and opened later with `mill runs --store ./mill-runs`.


---

[← spec index](index.md)
