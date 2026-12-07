## 18. TUI reference

The TUI starts when you run `mill` with no subcommand. It boots in front of you (the boot splash, §18.13), connects to the daemon and shows **the board**: every pipeline, one line each, sorted by what deserves a look. Everything else opens over the board as a popup (a run, plugins, stats) or in its place as a full-screen page (the pipeline view, new pipeline, settings, help), and closes back to it. The TUI arrives in 1.x; 1.0 is headless, and every screen here has a CLI command (§17.5). There are no tabs.

### 18.1 Design rules

These rules come from rex and apply to every mill screen. A change that breaks one needs a reason written next to it.

| # | Rule | In practice |
|---|---|---|
| 1 | **One screen.** | The board is home. Everything else is a popup over it or a page in its place (§18.1.1), and `esc` always leads back to it: from a page opened from another page (`?` on settings), back to that page first. *Changed in v2.3 (ADR-055): pages replace the board instead of covering it, following rex v2.* |
| 2 | **A row shows what you need to decide, nothing more.** | State, name, text, recent runs, age. Everything else is one `v` away. |
| 3 | **Columns appear only when a row needs them.** | The cost, long-run badge and budget columns, and the tag filter row, are hidden until some row has something to show in them. |
| 4 | **The header is the summary.** | `1 failed · 2 running · 14 ok today · $6.20 today`. If you read one line, read that one. |
| 5 | **Five keys in the help bar.** | `enter open · n new · e edit · R run · ? more`. Everything else lives under `?`. |
| 6 | **Rows fill the width exactly and never wrap.** | On narrow terminals, columns give way in a fixed order (§18.3); the text column shrinks last. |
| 7 | **Long sections fold.** | READY with more than 5 rows folds into its title line: `READY  12 hidden · 3 show`. |
| 8 | **Color is state, and only state.** | rex's state colors: blue `#6EA8FE` working, queued and pending · green `#4E9E6E` done · red `#F26B6B` failed · amber `#F5B94A` retrying, running long, or a health warning (`disk low`, `restart needed`, `stalled`) · grey `#8B91A1` skipped, cancelled and everything else. The glyph comes first and carries the meaning with no color. At most one colored word per row. |
| 9 | **Numbers are compact and aligned.** | `12m`, `812K`, `$4.10`, right-aligned in their column. Relative times on screen, absolute times in JSON. |
| 10 | **Popups are square and sized to fit; pages own the screen. Both swallow the mouse.** | Popups (run, plugins, stats, confirms): width `clamp(w-8, 60, 110)`. Pages (new pipeline, settings, help in the page frame of §18.1.1; the pipeline view, §18.7): the whole terminal. A click never changes the selection behind either. *Why (v2.3, ADR-055):* in a 60–110-column box, setting help and help rows were cut, help dropped whole groups on small terminals, the wizard's preview went away below 90 columns, and the dimmed board behind them was noise. rex v2 made the same change for the same reasons. |
| 11 | **Nothing moves unless it's running.** | Spinners only on running work. `reduce_motion` stops them, and the screensaver's drift. |
| 12 | **Every screen has a command.** | Each popup and page maps to a CLI command (§17.5). Nothing needs the TUI. |

**Rule 8 and rex.** mill's node and run states take rex's state tokens and colors (rex `docs/themes.md`, `docs/cli.md`):

| mill state | rex token | Color |
|---|---|---|
| `working` | `working` | blue `#6EA8FE` |
| `pending`, `queued` | `queued` | blue `#6EA8FE` |
| `done`, `cached` | `done` | green `#4E9E6E` |
| `failed`, `crashed`, `cancelled` by a budget | `failed` | red `#F26B6B` |
| `skipped`, `cancelled` by a person or a policy | `crashed` | grey `#8B91A1` |
| `retrying` | `warn` | amber `#F5B94A` |

- **Glyphs differ from rex.** mill keeps its own state glyphs (§4). In rex `⊘` is crashed and `◌` is queued; in mill `⊘` is disabled, `◌` is not trusted, and `↯` is crashed. A crashed run counts as failed on the board, so it is red, where rex draws crashed grey. rex's READY state has no mill counterpart, because mill never waits on a person.
- **Glyph before color.** Every state has a glyph, and the glyph alone carries the meaning, so nothing is lost with no color or for a reader with a color-vision deficiency.
- **When color is on.** Only on a terminal, with `NO_COLOR` unset or empty, `TERM` not `dumb` and no `--no-color`. `CLICOLOR_FORCE=1` forces it in a pipe. stdout and stderr decide on their own, so a redirected stream never gets ANSI codes. The same rule covers the TUI, `mill render`, the live diagram of `mill run` and the CLI's pretty output (§17.6).

**Simple surface, deep engine.** The board stays one line per pipeline however much happens underneath. Scheduling, retries, budgets, plugins, MCP and crash recovery all happen in `milld` and only reach the screen as a state, a word of text, or a square in the run history.

#### 18.1.1 Pages

*Influences: rex v2.* The frame, panes, size classes and keys follow rex's full-screen settings and help pages (`rex/docs/plans/r2/R04-fullscreen-settings-help.md`, `rex/docs/tui.md` "Page look") and its new-agent page (`rex/docs/plans/r2/R16-new-agent-flow.md`). mill keeps its own status line, five-key help bar and `:` line.

Settings (§18.10), help (§18.5.1) and new pipeline (§18.8) are **pages**: they take the whole terminal and the board isn't drawn behind them. They share one frame so they read as part of mill, not as boxes on top of it:

```
 ≋ mill › settings        Sound › Soundset                              ~/.config/mill/settings.lua   header
────────────────────────────────────────────────────────────────────────────────────────────────────  divider
 SECTIONS        │ rows of the selected section                                                       body
   …             │ …
─────────────────┴──────────────────────────────────────────────────────────────────────────────────  divider
 detail of the selected row (settings only)                                                           inspector
 SETTINGS  sound.set                                                         8 sections · 3 changed   status line
 j/k move · h/l change · / search · u reset · ? more                                                  help bar
```

| Region | What it shows |
|---|---|
| **Header** | ` ≋ mill › <page>` in the board header's place, so the logo doesn't move between the board and a page. In the middle the breadcrumb (`Sound › Soundset`), or the active search or filter (`/sound · 8 hits`). On the right what the page writes to or works in (`~/.config/mill/settings.lua`, `~/code/app · draft`), or `mill <version>` on help. |
| **Body** | Two panes split by `│`: a list on the left (sections, groups or sources; at most 24 columns, as wide as its longest entry plus a badge) and the content on the right. On the new-pipeline page the right pane is the preview. |
| **Inspector** | Settings only: four rows under the panes for the selected row (two under 30 rows). Help and new pipeline give the space to the panes. |
| **Status line** | The mode name at the left (`SETTINGS`, `HELP`, `NEW`; §18.4), then the page's context, then a short summary on the right. |
| **Help bar** | Five keys for the focused pane and mode (rule 5). The last row also takes `/` search, the `:` command line and echoes, as on every screen. |

**Panes and keys.** A page opens with the content pane focused. `tab` / `shift+tab` move focus between the panes. `1`–`9` jump to a section or group; on settings and help `[` / `]` step to the previous / next one (they wrap). On the left pane `j`/`k` move and `l` or `enter` focuses the content; on the content pane `h` only changes a value and never jumps back to the list, so moving can't change a setting by accident. `?` opens help on the page's keys; `esc` clears a search or filter first, then leaves (settings and help also close with `q`).

**Size classes.** 60 columns or more: panes side by side. Under 60: the left pane folds into a one-line strip under the header (`‹ Sound ›`, `‹ template ›`); the number keys (and `[` / `]`) still switch, and `tab` does nothing on settings and help. Lists window around the cursor with `↑ more` / `↓ more`, so every row is reachable at 80×24 without horizontal clipping. A resize reflows the panes on the next frame and keeps the cursor.

**States in words.** Every state has a glyph or a word besides its color (rule 8): `▸` on the cursor, `•` before a changed value, `[bracketed]` current option, `✓` `·` `!` `✗` marks, `(off)` on rows behind a switch that is off. A search or filter with no hit says so (`no setting matches “…”`) instead of showing an empty pane. Errors start with `✗` and warnings with `!`; they stay until the next key, never close the page and never drop what you typed.

**Mouse.** The wheel moves the focused pane. A click selects a section, group, step or row (as on the board, §18.5); rex's pages take the wheel only. A click on the last row opens the command line.

**Never over an agent.** `:settings` and `:help` typed on an agent screen (§18.6) leave it first, then open the page.

### 18.2 The board

```
 ≋ mill                                         1 failed · 2 running · 14 ok today · $6.20 today

 FAILED  1
 ▸ ✗  nightly-sweep    build: make check failed on all 3 tries          ■■■■■■■■■✗    9h
 RUNNING  2
   ↻  issue-to-pr      build · rate limited, retry in 40s               ■■■■■■■■■↻   12m
   ⠋  inbox-triage     classify · 4 of 9 messages                       ■■■■■■■■■■   12s
 READY  4
   ✓  morning-brief    posted digest to #daily · next 07:30             ■■■■■■■■■■    4h
   ✓  docs-drift       no drift · next on merge                         ■■■■■■■■✗■    2h
   ✓  release-notes    draft release v1.4.0 · next on tag               ■■■■■■■■■■    3d
   ○  best-of-3        never run · R for a dry run                                    -

 enter open · n new · e edit · R run · ? more
```

**Sections.** Pipelines sit in three sections by their latest state (the full table is in §4): **FAILED** (failed, `↯` crashed, and `⊗` cancelled by a budget), **RUNNING** (including retrying) and **READY** (ok, never run, `⊗` cancelled by a person or a policy, `⊘` disabled, and `◌` not trusted). Each title shows its count. `1`, `2`, `3` jump to a section. On a long READY, `3` also shows and hides it. When a pipeline changes section (a run starts or fails), the selection stays on that pipeline.

**Header.** One line: `N failed · N running · N ok today · $X today`. `N failed` counts every pipeline in FAILED, crashed and budget-cancelled ones included. `failed` is red while above zero. With `v`, it adds `· N runs today · p50 4m`.

**Command line.** `:` opens the command line on the last row (§18.5). `:run <pipeline> k=v …` runs a pipeline with inputs (`:run fix-flaky-test test=TestCache_Expiry`, `--dry-run` for a dry run) and `:pipe <expr>` runs a pipe expression (`:pipe sh "git log -5" | agent claude/haiku "summarize"`, §14.2). `tab` completes pipeline names and input keys. The new run's pipeline is selected when it starts. The board has no text field, so `i` only echoes this hint.

**Filter, sort, find.**
- `t` cycles the tag filter (`all · code · daily · mail …`). The filter row only shows while pipelines use more than one tag or a filter is active.
- `/` searches names, descriptions and tags. Tokens like `state:failed`, `trigger:cron`, `uses:linear` and `ok:<90` narrow further:

| Token | Matches |
|---|---|
| `state:failed`, `state:!ok` | Latest run state (`!` negates) |
| `tag:code` | Pipeline tags |
| `trigger:cron`, `trigger:webhook` | Trigger kind |
| `scope:project`, `scope:user` | Where the pipeline lives |
| `uses:linear` | Pipelines that use a plugin or part |
| `ok:<90`, `cost:>1`, `ran:<24h` | Numeric comparisons on success rate, typical cost, last run |

- `s` cycles the sort *inside* each section (attention, name, last run, success rate, cost), and `-` reverses it.
- Saved views from Lua (`mill.view "code" { filter = "tag:code" }`) are switched with `V`.

### 18.3 Row columns

By default a row shows five things: **state, name, text, runs, age**.

```
 ▸ ✗  nightly-sweep    build: make check failed on all 3 tries          ■■■■■■■■■✗    9h
     state name        text                                             runs          age
```

- **text** is the one thing worth knowing about that pipeline right now:

  | State | Text |
  |---|---|
  | failed | Where and why: `build: make check failed on all 3 tries` |
  | running | The current node and its progress: `build · loop 2/3` |
  | retrying | Why and when: `build · rate limited, retry in 40s` (amber) |
  | ok | The last result, then the next run: `draft PR #1293 · next on webhook`. The result comes from the run's `outputs.summary`, or the first output. |
  | crashed | Where, and how to go on: `fix: crashed during a daemon restart · F reruns from fix` |
  | cancelled (budget) | Which limit and how far it got: `budget: 2M tokens used at refactor · 3 of 5 repos done` |
  | cancelled (by a person or a policy) | `cancelled by you · F reruns from the node it stopped at` |
  | never run | `never run · R for a dry run` |
  | disabled | `disabled · :enable to turn its triggers back on` |
  | not trusted | `not trusted · triggers off · mill trust .` (a fresh clone's pipelines, §22) |
  | has validation errors | `2 validation errors · e to see them` (its triggers stay off, §7.8) |

- **runs** is the last 10 runs as squares, oldest to newest: `■` green ok, `✗` red failed, `↯` red crashed, `⊗` red cancelled by a budget or dim cancelled by a person, `↻` amber retrying, `■` blue running. `·` fills the strip when there are fewer than 10 runs.
- **age** is the time since the pipeline's last event, right-aligned against the edge. `-` means never.

`v` switches to the **detailed view**, which adds the columns you need to compare pipelines:

```
 ▸ ✗  nightly-sweep    build: make check failed (3/3)    ■■■■■■■■■■■■■■■■■■■✗   90%   6m · $0.30   cron 03:00   in 14h    9h
     state name        text                              runs (20)              ok    typical      trigger      next      age
```

**Conditional columns** (rule 3): they appear in both views only while a row needs them. Scope, cost today and budget sit between the text and the runs strip, in that order; the long-run badge sits between the last column and the age (§18.12):

```
 ▸ ✗  nightly-sweep    build: make check failed on all 3 tries       p   $0.31  82% $  ■■✗■■■■■■✗  ▴2×    9h
     state name        text                                          scope cost budget runs        badge  age
```


| Column | Shows while | Looks like |
|---|---|---|
| **cost today** | Any pipeline has spent something today | `$4.10`, right-aligned |
| **long-run badge** | Any run is taking well over its usual time | `▴2×` (§18.12) |
| **budget** | Any running run has used more than 80% of a budget | `82% $` in amber, `100%` in red when stopped |
| **scope** | Both project and user pipelines are shown | `p` / `u`, dim |

**Narrow terminals.** Columns give way in this order until the text has 20 columns: scope, trigger, typical, ok, cost today, budget, then the runs strip shrinks to 5 squares, then the long-run badge. After that the text shrinks, then the name (down to 12).

### 18.4 Focus modes

| Mode | Enter | Exit |
|---|---|---|
| Boot | launching `mill` | hands off to the board (or setup on first launch); `q`, `esc`, `ctrl+c` quit |
| Board | default | |
| Search | `/` (board, log, plugins, settings, help, new-pipeline lists) | `enter` keeps it, `esc` clears it (on a page a second `esc` leaves the page) |
| Command | `:` from any screen or mode except a text field or a pending confirm, or a click on the last row | `esc` (back to exactly where you were), or after the command runs |
| Run | `enter` on a pipeline | `esc` |
| Log | `L` in a run | `L` or `esc` |
| Agent screen | `enter` on an agent node in a run | `esc`, `qq`, `ctrl+]` |
| Pipeline view (page) | `e` | `esc` |
| New pipeline (page) | `n` or `:new` | `esc` leaves the pane, then the page (nothing written), or `enter` on the name creates |
| Plugins | `:plugins` | `esc` |
| Settings (page) | `S` or `:settings` | `esc` (clears a search first), `q` |
| Stats | `:stats` | `esc` |
| Help (page) | `?`, `:help [topic]` | `esc` (clears a filter first), `?`, `q`; back to the screen it was opened from |
| Confirm | `dd`, `:disable`, `:q` | `y` / `n` (`esc` is `n`). It takes nothing else: `:` and a click on the last row do nothing until it is answered, as in nvim's `confirm()` |

The mode name shows the way vim shows `-- INSERT --`: at the left of the status line on screens that have one (popups and pages: `RUN`, `LOG`, `VIEW`, `NEW`, `SETTINGS`, `HELP`), and at the left of the help bar on the board, which has no status line (the default board mode shows no name). The last row belongs to the help bar, the echo of the last command, or the command line and `/` search while you type, always starting at column 0.

### 18.5 Keys and mouse

**Board**

| Key | Action |
|---|---|
| `j`, `k`, `↓`, `↑` | Move selection |
| `g`, `G` | First / last row |
| `1`, `2`, `3` | Jump to Failed / Running / Ready; on a long Ready, `3` shows and hides it |
| `tab` | Next failed pipeline (wraps) |
| `enter` | Open the latest run (§18.6) |
| `R` | Run now (a dry run if it has never run) |
| `F` | Rerun the latest failed run from the node that failed |
| `e` | Open the pipeline view (§18.7) |
| `n` | New pipeline page (§18.8) |
| `v` | Simple / detailed rows |
| `t` | Cycle the tag filter |
| `/` | Search |
| `s`, `-` | Cycle sort / reverse it |
| `V` | Cycle saved views |
| `p` | Toggle the preview line under the selected row: description, trigger, budget, last outputs |
| `x` | Disable / enable the selected pipeline's triggers (confirm) |
| `dd` | Delete the selected pipeline (confirm; both files go to `.mill/trash/`) |
| `:` | Command line on the last row (below) |
| `?` | Help page (§18.5.1) |
| `S` | Settings page (§18.10) |
| `q`, `ctrl+c` | Quit (confirm with `:q`) |

**Mouse.** With `mouse_enabled` on (the default): click a row to select it, double-click to open its run, scroll to move the selection, click a filter chip to set the filter. Popups and pages swallow mouse events (pages handle their own clicks, §18.1.1), except a click on the last row, which opens the command line (not while a confirm waits). Hold Option (iTerm2, Terminal.app) or Shift (Ghostty, kitty) to select text natively, or turn `mouse_enabled` off.

**Command line.** `:` opens one command line, vim-style, on the terminal's last row with `:` in the bottom-left corner. It works from every screen except a pending y/n confirm: the boot screen, the board, every popup and page, the new-pipeline page outside its name field. In text fields (the new-pipeline page's name, any `/` search, the settings value editor) `:` types a colon. A confirm takes only `y`, `n` and `esc`, as nvim's `confirm()` does. Popups don't move; the line draws below them, and on a page it takes the help bar's row.

- Commands are `:[count]name[!] [args]`. Unique prefixes and vim's short forms work (`:q :mes :se`); an ambiguous prefix is `M1304`, and abbreviations never resolve by context. `!` forces (`:q!`). A number alone jumps to that row, node, step or line; before a command it repeats it (`:3undo`).
- `tab` completes commands (this screen's first, then global ones, alphabetical within each), pipelines, node ids, settings keys and values, `k=v` inputs and paths; several matches open a one-row wildmenu above the line (`<` `>` scroll it). `↑`/`↓` walk the history entries that start with what's typed (200 lines per user, `~/.local/state/mill/cmdline_history`, shared by every screen); `ctrl+r` searches it. `esc` cancels, `enter` runs.
- The result or error echoes on the same row in the usual shape (`error[M1305]: unknown sort "bogus" · help: …`) until the next key (12 s at most), and goes to `:messages`. A command from another screen echoes `M1307` naming where it works; global commands work everywhere.
- `:help commands` opens the help page on every command with its CLI equivalent; `:help <command>` and `:help <code>` open it on one (§18.5.1). `/` is search only, on the same row; no command starts with `/`.
- Codes: `M1302` an input isn't `key=value` · `M1303` no such input · `M1304` ambiguous abbreviation · `M1305` an argument isn't one of its values · `M1306` unknown command (with `did you mean`) · `M1307` the command works on another screen · `M1308` the command needs an argument.

#### 18.5.1 Help page

*Influences: rex v2.* Layout, filter, scrolling and the live legend follow rex's help page (`rex/docs/plans/r2/R04-fullscreen-settings-help.md`, `rex/docs/tui.md` "Help page"). The eight groups, `:help <topic|command|code>` and `:help commands` are mill's.

`?` (or `:help`) opens help as a page (§18.1.1). Nothing is dropped any more: a group that doesn't fit scrolls. The left pane lists the eight groups, the right pane shows the selected group's rows at full height. `?` on any screen opens help on that screen's group, and `esc` goes back to that screen.

124 columns, opened from the board:

```
 ≋ mill › help                                                                                                   mill 0.3.0
────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
 GROUPS          │ ── Navigation ─────────────────────────────────────────────────────────────────────────────────────────
 ▸ Navigation    │ j k ↓ ↑     move the selection
   Actions       │ g G         first / last row
   Mouse         │ 1 2 3       jump to Failed / Running / Ready; on a long Ready, 3 shows and hides it
   Modes         │ tab         next failed pipeline (wraps)
   Commands      │ /           search names, descriptions and tags; state:failed tag:code trigger:cron uses:linear ok:<90
   Run           │ t           cycle the tag filter
   Pipeline view │ s -         cycle the sort inside each section / reverse it
   Badges        │ V           cycle saved views
                 │ v           simple / detailed rows
                 │ p           preview line under the selected row: description, trigger, budget, last outputs
                 │ :           command line on the last row; :help commands lists every command
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
─────────────────┴──────────────────────────────────────────────────────────────────────────────────────────────────────────
 HELP  Navigation · 11 keys                                                                      :help <topic|command|code>
 j/k scroll · 1-8 group · tab groups · / filter · esc back
```

80 columns, filtered with `/dry`:

```
 ≋ mill › help      /dry · 3 hits                                    mill 0.3.0
────────────────────────────────────────────────────────────────────────────────
 GROUPS          │ 3 rows match “dry”
   Navigation    │ ── Actions ────────────────────────────────────────────────
 ▸ Actions       │ R               run now (a dry run if it has never run)
   Mouse         │ ── Commands ───────────────────────────────────────────────
   Modes         │ :run --dry-run  dry run with inputs · mill run --dry-run
   Commands      │ ── Pipeline view ──────────────────────────────────────────
   Run           │ R               dry run, states painted on the diagram
   Pipeline view │
   Badges        │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
─────────────────┴──────────────────────────────────────────────────────────────
 HELP · FILTER                                                    3 of 8 groups
 /dry▌
```

| Group | What it lists | `?` from here opens it |
|---|---|---|
| **1 Navigation** | Moving on the board: `j k g G 1 2 3 tab`, search and its tokens, `t s - V v p`, `:` | board |
| **2 Actions** | `enter R F e n x dd S ? q` | |
| **3 Mouse** | Clicks, double-click, wheel, the last row, native text selection | |
| **4 Modes** | Every focus mode (§18.4) with how to enter and leave it, `NORMAL`/`INSERT`, and the keys of the new-pipeline and settings pages under their own headings | new pipeline, settings (scrolled to their heading) |
| **5 Commands** | Every `:` command with its CLI equivalent | `:help commands` |
| **6 Run** | The run popup and log (§18.6), the agent screen | run popup, log, agent screen |
| **7 Pipeline view** | Every pipeline-view key (§18.7) | pipeline view |
| **8 Badges** | The legend: state glyphs, the runs strip, long-run badges, lint marks, drawn with the board's own styles and a live spinner (still with `reduce_motion`), so it always matches the screen | |

- **Groups.** `1`–`8` pick a group and `[` / `]` step through them; on the left pane `j`/`k` move and `enter` or `l` moves to the rows. A new group starts at the top.
- **Scroll.** On the rows: `j`/`k`, `ctrl+d`/`ctrl+u`, `pgdn`/`pgup`, `g`/`G`, and the wheel. Long descriptions wrap under their key.
- **Filter.** `/` (typed on the last row) keeps the rows whose key or description contains every word, from every group at once, under their group's heading. Groups with no hit are dimmed on the left; no hit at all reads `no match for “…”`. The header shows the query. `enter` keeps the filter, `esc` clears it, a second `esc` closes.
- **`:help <topic|command|code>`.** A group name (`:help run`) opens that group. A command (`:help pipe`) opens Commands on its row, with its arguments, CLI equivalent and full text. An error code (`:help M2110`) shows the code's page in the right pane, the same text as `mill explain` (§29.5). A word that is both resolves in that order (`:help run` is the Run group; `:help :run` the command). Unknown topics echo `M1306` with `did you mean`.
- **Off rows.** Keys and commands behind a setting that is off (the Mouse group with `mouse_enabled` off, sound commands with `sound.set = off`) stay listed, dimmed and tagged `(off)`.
- **Status line.** `HELP`, the group and its row count; on the right the `:help` forms. Help bar: `j/k scroll · 1-8 group · tab groups · / filter · esc back`.
- **Narrow.** Under 60 columns the groups fold into the strip `‹ Navigation ›`.

**CLI parity:** `mill <command> --help`, `mill explain <code>` (§17.5).

### 18.6 Run

`enter` opens the selected pipeline's latest run in a popup (`mill runs` and `:runs` list older ones; `enter` on any of them opens it the same way). One row per node, in run order, with a timeline column, so the whole run reads in one glance:

```
┌ issue-to-pr#42 · ↻ retrying · 12m · 812K tk · $4.10 of $15 ───────────────────────────────────────┐
│                                                                                                   │
│  ✓ webhook    event #1287 "Webhook sender drops events on 429"  ▏                             0s  │
│  ✓ ws         mill/issue-1287                                   ▏                             1s  │
│  ✓ plan       claude/opus · risk medium, 3 files · 210K tk       ████████████              5m38s  │
│  ✓ scope      pass                                                           ▏                0s  │
│    └─ else  – hand-back  skipped · scope passed                                                   │
│  ↻ build      try 2 · rate limited · next try in 40s · loop 2/3                   ░░░        40s  │
│    └ try 1 ✗  M6201 rate limited by the provider (429)                        ████         1m31s  │
│  ○ review                                                                                         │
│  ○ pr                                                                                             │
│  ○ ping                                                                                           │
│                                                                                                   │
│  enter agent · L log · F rerun from here · gi items · esc back                                    │
│                                                                                                   │
└───────────────────────────────────────────────────────────────────────────────────────────────────┘
```

- **Columns:** state, node, what it did (or is doing), a timeline bar on the run's own clock (`░` is time an attempt spent waiting to retry), and duration. Nodes in `each` mode show `3/5` and expand with `za`.
- **Title:** run, state, elapsed time, tokens, and cost against the budget. The budget turns amber over 80%.
- **`enter` on an agent node** shows its screen, view-only, repainted by the daemon so it appears at once. `esc`, `qq` or `ctrl+]` goes back.
- **`L`** turns the popup into the log (below). **`gi`** shows the selected node's input and output items (`i` stays as a quiet alias for one release). **`F`** reruns from the selected node, reusing earlier outputs. **`c`** cancels the run (confirm).
- **Branches** show as indented rows under the node that split (`├─ true`, `└─ else`), never as top-level rows: in the drawing, `hand-back` sits under `scope` on its `else` branch. Skipped branches are dim with the reason.
- **Retries** are new attempts (§4). The node's row shows the current attempt (`try 2`, with `░` while it waits out its backoff). Each failed attempt stays `failed` as its own sub-row under it (`└ try 1 ✗` with its code), and `enter` on that sub-row shows its cause.
- **Live:** the popup follows the run. When it finishes, the title turns green or red and the result line (`draft PR #1293`) appears at the bottom.

**Log.** `L` inside a run shows its log in the same popup:
- One line per event: relative line numbers (the current line shows its absolute number), time, a colored bar per node, node, level, message.
- Agent output is folded under the line that started it (`▸ 214 lines of agent output`). `za`, `zo`, `zc` open and close folds.
- `/` searches and highlights. `n` and `N` jump between hits. `f` follows new lines. `o` shows only the selected node. `gx` explains an error code on the line.
- `L` or `esc` goes back to the run.

### 18.7 Pipeline view

`e` on the board opens the selected pipeline's diagram, full screen. The view is read-only: the TUI has no graph editor, palette or inspector. The diagram is the `.mmd` file (§7), drawn by the same renderer as `mill render` (§17.7), so the TUI, `mill render` and the live diagram of `mill run` always draw a pipeline the same way.

| Key | Action |
|---|---|
| `h j k l`, arrows | Pan, when the diagram is larger than the screen |
| `e` | Open the `.mmd` in `$EDITOR` (`mill edit <p>`) |
| `E` | Open the `.lua` spec in `$EDITOR` (`mill edit <p> --spec`) |
| `gx` | Explain the code of the first problem listed |
| `esc` | Back to the board |

- **Editing is `$EDITOR`.** `e` hands the terminal to `$EDITOR` and the view comes back when it exits. The view polls both files' modification times and re-renders whenever one is saved, from `$EDITOR`, `git checkout` or anywhere else.
- **Live states.** While the pipeline has a live run, each node shows its state from that run and changes as the run goes (rule 8). `enter` opens the run popup (§18.6).
- **Problems.** Validation runs on every re-render. A node with a problem gets a badge in its title (`✗` error, `!` warning), and the problems are listed under the diagram with their codes from §7.8 (`✗ M3060 summarize: no spec`). A pipeline with errors keeps its triggers disarmed (§7.8).

#### How the diagram is drawn

**Layout.** Layered, Sugiyama-style. The diagram flows in the file's direction: top to bottom for `TD`, left to right for `LR`. Each node sits one layer past its furthest upstream node. Within a layer, nodes are ordered to reduce edge crossings. The layout comes from the `.mmd` alone, with no manual positions and no layout file, so the same file at the same width always draws the same way.

**Width.** The diagram fits 80 columns by default, or the terminal's width. Long labels are cut with `…`. When cards don't fit, nodes draw compact, one line each (`[◆ plan ✗]`). When that doesn't fit either, the diagram keeps its size and the view pans.

**Nodes.** Each node is a card, 17 cells wide:

```
┌ ◭ judge ─────✗┐      title: part glyph, node ID, and a badge (state during a run, else a problem)
│pick a winner  │      line 1: the label from the .mmd
│agent.judge    │      line 2: the part from the spec (uses)
└───────────────┘
```

| Shape | Drawn as |
|---|---|
| rect `id[Label]` | A card with square corners `┌┐└┘` |
| rounded `id(Label)` | A card with round corners `╭╮╰╯` |
| diamond `id{Label}` | A card with `◇` before the label; each edge out of it carries its port label |
| stadium `id([Label])` | A one-line terminal, `( start )`, with no card |
| subgraph | A dashed box `┌┄┐` around its nodes, with its title on the top border |

**Glyphs.** Each part has a glyph. Built-ins: `$` sh, exec · `⊨` check · `≡` data parts · `?` if · `⋔` switch · `⋈` merge · `↻` loop, agent.loop · `⊢` assert · `↪` handoff · `◷` wait · `▣` pipeline · `◆` agent · `⧉` agent.fanout · `◭` agent.judge · `◇` agent.review · `⊙` agent.extract · `⑂` git parts · `⇡` gh parts · `⇄` http, openapi · `◎` mcp · `▤` file parts · `♪` notify. Plugins set their own (`glyph` in the part manifest, §9.7). State glyphs are those of §4.

**Edges.**

| Edge | Drawn as |
|---|---|
| `a --> b` | `──▶` solid (`▼` at the end in `TD`) |
| `a -->\|port\| b` | Solid, with the port label on the first straight run: `─ false ─▶` |
| `a -.-> b` | `┄┄▷` dotted: order only, no items |

Edges route in right angles through the gaps between cards and merge into trunks (`├`, `┬`) where one node feeds several. During a run, an edge that carried items shows the count before its arrow (`─ 3 ─▶`).

A `TD` diagram with a stadium start and a diamond, at 80 columns:

```
               ( start )
                   │
                   ▼
           ┌ ⊨ test ───────┐
           │◇ tests pass?  │
           │check          │
           └──┬─────────┬──┘
         true │         │ false
        ┌─────┘         └─────┐
        ▼                     ▼
┌ $ passed ─────┐     ┌ $ failed ─────┐
│tests passed   │     │tests failed   │
│sh             │     │sh             │
└───────────────┘     └───────────────┘
```

**Implementation.** `internal/render` lays out the graph on a grid of cells and draws it, with a separate style layer, so a state change repaints colors without a new layout. `mill render`, the live diagram of `mill run` and this view all use it.

### 18.8 Wizards

#### New pipeline (`n`)

*Influences: rex v2.* The page frame, the in-memory choice and errors that never close the page follow rex's new-agent page (`rex/docs/plans/r2/R16-new-agent-flow.md`). mill has no graph builder (ADR-057): the page picks where a pipeline starts and its name, and the pipeline itself is written as text in `$EDITOR`. The step checklist, the trigger and budget forms and the LLM drafter of v2.3 are gone.

`n` on the board, or `:new`, opens the new-pipeline page (§18.1.1), `≋ mill › new pipeline`. The left pane lists where to start; the right pane previews the result with the same renderer as `mill render` (§17.7), or shows the chosen source's list.

| Start from | What it writes | CLI |
|---|---|---|
| **template** (default) | A built-in or plugin template pair, picked from a list with its preview | `mill new <name> --from template:<id>` |
| **duplicate** | A copy of a pipeline you have; its triggers (`pipeline.on`) start as `manual`, so a copy never fires twice by accident | `mill new <name> --from pipeline:<p>` |
| **import a .mmd** | A `.mmd` file and the `.lua` next to it (`tab` completes the path, `o` opens a file picker) | `mill import <file.mmd>` |
| **blank** | A one-node pair that passes `mill validate` | `mill new <name>` |

Then the **name** (kebab-case, suggested from the source) on the bottom of the right pane. `enter` on the name writes `<name>.mmd` and `<name>.lua` into the project's pipelines directory (§7.1), opens the pipeline view (§18.7) and hands the terminal to `$EDITOR` on the `.mmd`. Nothing is written before that.

**Keys.** `j`/`k` move, `enter` picks and goes on, `tab` switches panes, `/` filters the template list, `o` opens the file picker, `i` edits the name, `gx` explains an error, `?` opens the help page on these keys (§18.5.1), `esc` leaves the innermost thing and then the page.

**Status line:** `NEW`, the source, and `nothing is written until create`.

**Errors** stay on the page, are echoed on the last row (§18.5) and are kept in `:messages`: `M1210` bad name, `M2205` name taken, `M2309` unknown template, and for an import `M2302` newer `mill:` version, `M2303` unreadable source, `M2306` too large or binary, plus any validation error of the pair (§7.8).

**CLI parity:** `mill new <name> [--from template:<id>|pipeline:<p>] [--scope project|user]`, `mill import <file.mmd> [--spec <file.lua>]` (§17.8).

#### First-run setup (`mill setup`)

The first `mill` on a new machine runs setup right after the boot splash (§18.13), and `mill setup` runs it again any time. Each step shows what it found and what it will change, and asks once:

1. **Agents:** finds agent CLIs on `PATH` (Claude Code, Codex, Gemini, Aider, OpenCode, Ollama), checks each is signed in, and writes their entries to `init.lua`.
2. **Sound:** plays a short preview of each soundset and asks which one, or off. Also asks about the startup voice.
3. **Shell:** offers completion and the `≋` prompt segment for your shell, showing the exact lines before adding them.
4. **Trusted folders:** asks where agents may skip folder-trust prompts. Refuses `/`, your home folder, relative paths and `..`.
5. **Starter plugins:** offers `mill/github` and `mill/slack`, and `mill/rex` if rex is installed.
6. **Example:** writes `.mill/pipelines/hello.mmd` and `hello.lua`, a two-step pipeline you can dry-run at once.
7. **Daemon:** starts `milld`.

`--yes` accepts every default, `--preview` prints what it would do and changes nothing, and `--force` overwrites an existing `init.lua` (after backing it up).


### 18.9 Plugins

`:plugins` opens mill's app manager over the board. `tab` cycles its views: **installed · updates · available · mcp · agents**. One row per item: state, name, version (`1.2.0 → 1.3.0` when an update waits), what it provides, health, and how many pipelines use it. The line under the list shows the selected item's permissions, secrets and users.

**Keys**

| Key | Action |
|---|---|
| `i` | Install the selected plugin (Available view) |
| `u` / `U` | Update the selected plugin / all of them |
| `x` | Remove (refused while pipelines use it; the error lists them) |
| `enter` | Open the full detail page |
| `c` | Run its health check now |
| `t` | Agents view: run `mill agent test` on the selected agent |
| `gd` | Open its manifest, or the line in `init.lua` that declares it |
| `/` | Filter installed plugins, or search the registry in Available (typed on the last row; the popup shows the active filter) |

**Rules**
- **Permissions are explicit.** Installing shows everything the plugin asks for. An update that asks for *new* permissions shows only what changed and needs a confirm; an update that asks for nothing new applies with one key.
- **Never mid-run.** Updates and removals apply between runs. A run always finishes with the plugin versions it started with (they're recorded on the run).
- **Health is checked, not assumed.** Each plugin's parts answer a ping, MCP servers are checked for running and signed in, agent CLIs for installed and signed in, secrets for resolving. Problems show in the health column with the same error codes as everywhere else, and `gx` explains them.
- **Hands-off updates (optional).** `plugins.auto_update` can be `off` (default), `patch` or `minor`. Automatic updates still never add permissions; those wait for you on this page.
- **Dev plugins** (`mill plugin dev <dir>`) show as `dev` with a hot-reload marker and are never auto-updated.

**CLI parity:** `mill plugin ls|info|add|update|rm|search`, `mill mcp ls`, `mill agent ls|test`.


### 18.10 Settings

*Influences: rex v2.* The two-pane page, section badges, search across sections, the inspector and the empty states follow rex's settings page (`rex/docs/plans/r2/R04-fullscreen-settings-help.md`, `rex/docs/tui.md` "Settings page", `rex/docs/settings.md`). The registry, the sections and the editing keys are mill's.

`S` (or `:settings`) opens the settings page (§18.1.1). It's a view of the settings registry (§19.6), so every setting appears here automatically, with its type, default, help text and validation. Nothing is hidden in a file you have to find.

124 columns, the Sound section:

```
 ≋ mill › settings        Sound › Soundset                                                       ~/.config/mill/settings.lua
────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
 SECTIONS        │ Sound
   General       │ ▸ Soundset                                                                                  ◂ • foundry ▸
   Runs        2 │   Volume                                                                                              0.6
   Agents        │   Voice                                                                                                on
   Plugins       │   Interface                                                                                            on
   Appearance    │   Editing                                                                                              on
 ▸ Sound       1 │   Runs                                                                                                 on
   Gateway       │   When                                                                                             always
   Advanced      │   Quiet hours                                                                                           –
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
                 │
─────────────────┴──────────────────────────────────────────────────────────────────────────────────────────────────────────
 id sound.set · default millrace · • changed · applies now · mill config set sound.set
 sets   [foundry]   millrace   chiptune   bell   off                                          h/l cycle · p preview · K more
 The soundset for run, interface and startup sounds (§18.11). off silences them all.
 SETTINGS  sound.set                                                              8 sections · 3 changed · changes apply now
 j/k move · h/l change · / search · u reset · ? more
```

80 columns, searching with `/sound`:

```
 ≋ mill › settings      /sound · 8 hits                             settings.lua
────────────────────────────────────────────────────────────────────────────────
 SECTIONS        │ 8 settings match “sound”
   General       │ Sound
   Runs        2 │ ▸ Soundset                                      ◂ • foundry ▸
   Agents        │   Volume                                                  0.6
   Plugins       │   Voice                                                    on
   Appearance    │   Interface                                                on
 ▸ Sound       1 │   Editing                                                  on
   Gateway       │   Runs                                                     on
   Advanced      │   When                                                 always
                 │   Quiet hours                                               –
                 │
                 │
                 │
                 │
─────────────────┴──────────────────────────────────────────────────────────────
 id sound.set · default millrace · • changed · now
 sets   [foundry]   millrace   chiptune   …                   h/l cycle · K more
 The soundset for run, interface and startup sounds. off silences them all.

 SETTINGS · SEARCH  sound.set                                8 hits in 1 section
 /sound▌
```

**Layout**
- **Left:** the sections, `1`–`8` in order: General, Runs, Agents, Plugins, Appearance, Sound, Gateway, Advanced. A dim number after a section counts its settings that differ from the default.
- **Right:** one row per setting of the selected section: its name, and its value flush right. A `•` before a value means it differs from the default; the cursor row shows `◂ value ▸` when `h`/`l` can change it. A value set by a higher layer is dim, with its source after it (`init.lua:9`).
- **Inspector:** four rows under the panes (two under 30 rows) for the selected setting: its **id** (what `mill config set` takes), its **default**, whether it's changed, **when it takes effect** (`now`, or `next run` for values a running one already read), the CLI to set it; then the **options** with the current one in brackets, or the numeric range; then the help text. `K` shows the full help text when it's longer.
- **Header:** `≋ mill › settings`, the breadcrumb (`Sound › Set`) or the search, and the file changes are written to.
- **Status line:** the `SETTINGS` mode, the setting id under the cursor (`sound.set`), and how many settings are changed.

**Editing**

| Key | Action |
|---|---|
| `j` / `k` | Next / previous setting (on the left pane: section) |
| `tab` / `shift+tab`, `1`–`9`, `[` / `]` | Switch pane; jump to a section; previous / next section |
| `h` / `l` | Previous / next value for choices (`◂ millrace ▸`), or −/+ for numbers and sliders. On a setting with no values to step through, nothing |
| `enter` / `space` | Toggle on/off, or open a text value for editing |
| `i` | Edit a text value in place; `esc` cancels, `enter` saves, `ctrl+u` clears. A refused value keeps the editor open and says why |
| `p` | Preview: plays the sound, shows the color, or renders a sample row |
| `u` | Reset to the default |
| `gd` | Go to where the value is set: opens `init.lua` or `.mill/mill.lua` at that line |
| `K` | The full help text of the setting |
| `/` | Search every setting by name, id, section or help text (typed on the last row) |
| `?` | Help page, on these keys (§18.5.1) |
| `esc`, `q` | Back to the board (`esc` clears a search first) |

**Search.** `/` filters live across every section: the right pane lists the hits grouped by section under a match count, the header shows the query, and sections with no hit are dimmed on the left. No hit reads `no setting matches “…”`. `enter` keeps the filter and the row you picked; `esc` clears it and goes back to the row you were on; a second `esc` closes the page.

**Rules**
- Changes apply immediately and are written to the managed `settings.lua` (§19.1). There's no save button and no restart.
- A value set in `init.lua`, a project file, an environment variable or a flag is shown with its source (`init.lua:9`) and can't be changed here, because the higher layer would override it anyway. `enter`, `h`/`l`, `i` and `u` refuse on the status line with the source; `gd` takes you to it.
- Invalid values are refused with the same error format as everywhere else (§29), and the old value stays.
- Every setting on the page is also reachable as `mill config get|set <id>`.

**Appearance section.** `theme` and `density` (§19.6) among others. The page itself is drawn in the theme it sets, live. rex v2's `accent_color` row and bundled themes aren't adopted: color in mill is state only (rule 8). The proposal is open question 18.


### 18.11 Sound

mill makes small sounds as you use it and as runs progress, so you can follow what's happening without looking. Sound is on by default in the TUI and never plays anywhere else.

**Soundsets.** A soundset is a named collection of short sounds, one per event. Built-in sets (exact recipes in Appendix A):

| Set | Character |
|---|---|
| `millrace` (default) | Water and wood: soft clicks, a sluice opening, drops, a turning wheel |
| `foundry` | Industrial: switches, conveyor clunks, a press, a furnace roar for failures |
| `chiptune` | 8-bit blips and arpeggios |
| `bell` | Only the terminal bell, for failures and finished runs |
| `off` | Silence |

**Events**

| Group | Event | When it plays |
|---|---|---|
| Startup | `startup` | The spoken "mill" when the boot splash hands off to the board (below) |
| Interface | `boot_ok`, `boot_warn`, `boot_fail` | A boot splash row appears with that status (§18.13). SKIP rows are silent |
| Interface | `tick` | Moving the cursor (`j`/`k`, `h`/`l`) |
| | `open`, `back` | Opening a screen, pipeline or run; going back |
| | `toggle` | Switching a setting, folding, changing a filter |
| | `error` | Any error shown in the statusline |
| Pipelines | `save` | A pipeline file was saved and the view re-rendered (§18.7) |
| | `lint_ok`, `lint_fail` | Validation passed / found problems |
| Runs | `run_start` | A run started (by you or a trigger) |
| | `node_done` | A node finished |
| | `retry` | A node is retrying |
| | `run_done` | A run finished successfully |
| | `run_failed` | A run failed |

**Startup voice**

Like rex, mill greets you by name. When the boot splash hands off to the board, a voice says **"mill"** once.

- **A different voice from rex.** The two tools should be told apart by ear. Direction for the recording: calmer and lower than rex's, with a slightly mechanical or "machine floor" texture to match the mill theme. The final voice is still to be made; until then the slot holds a placeholder.
- **The asset.** One short clip, `sounds/voice/mill.ogg`, embedded in the binary. Target under 800 ms, loudness-normalized to match the soundsets, with no music bed.
- **When it plays.** Once per TUI launch, at the hand-off from the boot splash (§18.13), never during its cascade. Not after a failed boot, not on daemon restarts, and never from the CLI.
- **Rules.** It follows the same rules as every other sound: off with `sound.voice = false`, silent during quiet hours, skipped with no audio device. Custom soundsets can replace it by mapping their own `startup` file, or leave it out to stay silent.

**Behavior**
- **Short and quiet.** Interface sounds are under 60 ms and mixed low. Run sounds can be longer (up to about half a second for `run_done` and `run_failed`).
- **No machine-gunning.** Holding `j` plays at most one `tick` every 40 ms. A pipeline chimes at most once every 1.5 s, and bursts of `node_done` from a wide fan-out are merged into one.
- **Low latency.** Sounds are embedded, decoded once at startup and played from memory, so they keep up with keystrokes.
- **Silent fallback.** With no audio device (SSH, containers, CI) mill plays nothing and never errors. The CLI, `--local` runs and anything not attached to a terminal never play sounds.
- **Your rules.** Groups can be turned on or off separately. `sound.when` can be `always`, `unfocused` (run sounds only when the terminal isn't focused, where the terminal reports focus) or `never` during `sound.quiet_hours`.
- **Custom soundsets.** A folder in `~/.config/mill/sounds/<name>/` with a `soundset.lua` that maps event names to `.wav` or `.ogg` files. Missing events fall back to the default set. Plugins can ship soundsets too (`provides.soundsets`).
- **From Lua.** `mill.sound.play("run_done")` in a hook or command, and `mill.setup { sound = { set = "foundry", volume = 0.6 } }` in config.


### 18.12 Screensaver, long runs, detach

**Screensaver.**

After 5 minutes (`screensaver.after_minutes`) with no key or mouse event, the screen gives way to the logo in the center with the live counts under it:

```
            ≋ mill

1 failed · 2 running · 14 ok today
```

- **Same size as rex's.** The logo is one line of normal text, the mark and the name (`≋ mill`), the same size and placement as rex's `∴ rex`. It isn't a large banner or block letters. Both tools' screensavers look like a matched pair.
- **Live counts.** Daemon events keep the counts current. `failed` shows in red while above zero; everything else stays dim. While the daemon is unreachable, the reconnect status shows under the counts.
- **Waking is safe.** Any key or mouse event (click, wheel) brings the screen back, and that key or click does nothing else. An `enter`, `R` or `ctrl+c` that wakes mill never opens, reruns or quits anything, and a half-typed `dd` from before is dropped.
- **Only when you're idle.** It only starts over the bare board. Popups, pages (the pipeline view, new pipeline, settings, help), the command line and confirmations never time out, because there you're in the middle of something.
- **Burn-in safe.** Once a minute it moves a little (at most 6 columns and 2 rows from the center). With `reduce_motion` on it stays centered.
- **Costs nothing.** No CPU while idle: spinners stop and one timer fires at most once a minute. It plays no sound. The startup voice and run sounds are separate.
- **Keep awake (macOS).** With `screensaver.keep_awake` on (the default), mill runs `/usr/bin/caffeinate -d -w <mill pid>` while the screensaver shows, so the display doesn't sleep. It's stopped when the screensaver goes away or the TUI exits, and `-w` ends it if mill dies. On other systems the setting does nothing. If macOS turns the display off sooner than `screensaver.after_minutes`, mill doesn't turn it back on, so set the minutes below the system's display timeout.


**Long-run badge.** A small column before the age flags runs that are taking longer than the pipeline usually does (its p50 duration). The column is hidden while no row has a badge:

| Badge | Running for |
|---|---|
| (blank) | under 1.5× typical |
| `▴2×` dim | 1.5–3× typical |
| `▴4×` amber | 3–6× typical |
| `▴8×` red | 6× typical or more |
| `▴8×` red, inverse | past the run's `max_wall` (it's about to be cancelled) |

**Stats.** `:stats` opens one table: per pipeline, runs, success rate, p50 and p90 duration, and cost for today, 7 days and 30 days, with totals on the last line. `mill stats` prints the same.

**Detach without quitting.** `:bg` or `:detach` saves the selection, view and filter and exits the TUI. The daemon and every run continue. The next `mill` restores them once.


### 18.13 Boot splash

Every time `mill` opens the TUI from a terminal, it boots in front of you before the board appears. The splash is a clone of rex's bootloader, made for mill: the same status tokens, colors, timing, failure screen and sounds, with mill's own steps and words, so the two tools start up as a matched pair.

Only a bare `mill` shows it. Subcommands, pipes, `--json` and anything not attached to a terminal never do; they report problems as normal errors (§29.2).

```

  ≋ ミル · mill machine intelligence logistics layer
  起動中 booting...  1.12s

  [  OK  ] log.init            · ~/.local/state/mill/logs/tui.log
  [  OK  ] paths.ensure        · config + state dirs ok
  [  OK  ] tty.probe           · 124x34 · truecolor · en_US.UTF-8
  [  OK  ] config.load         · ~/.config/mill/init.lua + settings.lua
  [  OK  ] project.trust       · ~/code/app · trusted · .mill/mill.lua
  [ SKIP ] theme.apply         · default
  [  OK  ] audio.init          · soundset=millrace · vol=0.60 · voice=true
  [  OK  ] audio.load          · millrace · 起動準備
  [  OK  ] parts.load          · 部品 · 41 built-in · 23 from plugins
  [ WARN ] plugins.verify      · 8 plugins · lock ok · notion: auth expired (M6202)
  [  OK  ] agents.probe        · claude · codex · gemini · ollama
  [  OK  ] keymap.bind         · board + view bindings ready
  [  OK  ] socket.resolve      · ~/.cache/mill/milld.sock
  [  OK  ] daemon              · already running · pid 48213
  [  OK  ] client.dial         · connected · 2ms
  [  OK  ] handshake           · 接続 · mill-tui · milld 0.5.0
  [  OK  ] subscribe           · 受信中 · event stream open
  [  OK  ] snapshot.parse      · 7 pipelines · 1 failed · 2 running · 4 ready
  [ WARN ] pipelines.lint      · 配管 · 6 clean · best-of-3: M3204
  [  OK  ] triggers.arm        · 水門 · 3 cron · 1 webhook · 1 git · next 03:00
  [  OK  ] state.restore       · selected=nightly-sweep · view=all
  [  OK  ] renderer.warm       · styles cached

                                                                            準備完了 ready · 1.31s
```

**Layout**

- **Header:** the mark and the name in katakana, `≋ ミル` (rex's is `∴ レックス`), then `· mill machine intelligence logistics layer` in dim text.
- **Status line:** `起動中 booting...` with the elapsed time, updating live. On a failure it changes to `起動失敗 boot failed` in red.
- **One row per step:** `[ STATUS ] <step>  · <what it found>`. The step name sits in a fixed 18-cell column (east-asian-width aware), with a 2-cell left margin. The splash is full screen, with no overlay and no board behind it.
- **Ready line:** `準備完了 ready · 1.31s`, right-aligned and green, once the last step is done.
- **Words.** The Japanese is shared with rex where the meaning is the same (起動中 booting, 準備完了 ready, 起動失敗 boot failed, 起動準備 getting ready, 接続 connected, 受信中 receiving). mill adds its own words for its own steps: 部品 *parts*, 配管 *piping* and 水門 *sluice gate*, for the triggers that let runs through. When `tty.probe` falls back to ASCII, the Japanese is dropped and `≋` becomes `~`.

**Statuses**

| Token | Color | Meaning | Boot continues | Sound |
|---|---|---|---|---|
| `[  OK  ]` | green, bold | The step worked | yes | `boot_ok` |
| `[ WARN ]` | amber | It worked with a problem mill can live with: the board opens, and the warning stays in `:messages` | yes | `boot_warn` |
| `[ SKIP ]` | grey | Nothing to do: first run, sound muted, no project here | yes | none |
| `[ FAIL ]` | red, bold | mill can't open the board. The splash freezes (below) | no | `boot_fail` |
| `[  ..  ]` | blue | The step is still working after 250 ms, usually `daemon` starting `milld`. The row is replaced in place when it finishes | waits | none |

The bracket characters are always grey; only the word inside is colored.

**Steps.** They run in this order, because later steps use what earlier ones found. Every rex step has a mill counterpart (`config.load` is rex's `settings.load`, `parts.load` its `registry.load`). `project.trust`, `plugins.verify`, `agents.probe`, `pipelines.lint` and `triggers.arm` are mill's own.

| # | Step | Checks | OK shows | Other outcomes |
|---|---|---|---|---|
| 1 | `log.init` | Opens the TUI log | the log path | WARN `logging to stderr` |
| 2 | `paths.ensure` | Config and state folders exist and are private (0700) (§20) | `config + state dirs ok` | FAIL can't create or tighten them |
| 3 | `tty.probe` | Size, color depth and locale | `124x34 · truecolor · en_US.UTF-8` | WARN non-UTF-8 locale (ASCII fallback) |
| 4 | `config.load` | Loads `init.lua` and `settings.lua` (§19). Lua config returns at M2, read by `milld`; before that, settings come from `MILL_*` variables only | the files loaded | SKIP no `init.lua` yet (defaults) · WARN a Lua error such as `M8001` (defaults, shown under the board's header) |
| 5 | `project.trust` | Finds `.mill/` above the current folder and checks trust (§22) | `~/code/app · trusted` | SKIP no project here · WARN not trusted: config loaded data-only, pipelines disarmed (`M9101` · `mill trust .`) |
| 6 | `theme.apply` | The color scheme | its name | SKIP default |
| 7 | `audio.init` | Opens the audio device with the soundset, volume and voice settings | `soundset=millrace · vol=0.60 · voice=true` | SKIP muted, `off`, quiet hours or no audio device |
| 8 | `audio.load` | Decodes the soundset into memory | `millrace · 起動準備` | SKIP muted |
| 9 | `parts.load` | The built-in parts registry merged with plugin parts | `部品 · 41 built-in · 23 from plugins` | FAIL built-ins corrupt · WARN a plugin's parts ignored (named) |
| 10 | `plugins.verify` | Installed plugins match `mill.lock`; MCP servers reachable | `8 plugins · lock ok` | SKIP none installed · WARN a changed plugin is disabled (`M5301`), an MCP server needs a login (`M6202`) |
| 11 | `agents.probe` | Agent CLIs from the registry on `PATH` (§11) | the agents found | WARN a pipeline uses an agent that isn't installed (`M6101`) |
| 12 | `keymap.bind` | Default keys plus overrides from Lua | `board + view bindings ready` | WARN a binding in `init.lua` is invalid (ignored) |
| 13 | `socket.resolve` | The daemon socket path (§20): `$XDG_RUNTIME_DIR/mill/milld.sock` on Linux, else `~/.cache/mill/milld.sock` (always on macOS), or `MILL_SOCKET` | the path | FAIL no path can be resolved, or it's longer than the OS allows (`M7002`) |
| 14 | `daemon` | `milld` answers on the socket; starts it if not | `already running · pid 48213` or `started · pid 48213 · 38ms` | FAIL `milld` missing or exits during startup |
| 15 | `client.dial` | Connects to the socket | `connected · 2ms` | FAIL the socket disappeared |
| 16 | `handshake` | `Hello`, versions, the first `Snapshot` (§16) | `接続 · mill-tui · milld 0.5.0` | FAIL version or protocol mismatch (`M7003`) |
| 17 | `subscribe` | Opens the event stream | `受信中 · event stream open` | FAIL the daemon refused |
| 18 | `snapshot.parse` | Counts from the snapshot | `7 pipelines · 1 failed · 2 running · 4 ready` | SKIP no pipelines yet |
| 19 | `pipelines.lint` | The daemon's validation results for every pipeline (§7.8) | `配管 · 7 pipelines · lint clean` | SKIP none · WARN some have problems (counts plus the first one) |
| 20 | `triggers.arm` | Triggers armed in `milld` (§13) | `水門 · 3 cron · 1 webhook · 1 git · next 03:00` | SKIP nothing to arm · WARN one couldn't arm, for example the webhook port is in use (`M4401`) |
| 21 | `state.restore` | The saved selection, view and filter, or a `:bg` detach (§18.12) | `selected=nightly-sweep · view=all` | SKIP first run |
| 22 | `renderer.warm` | Builds and caches styles | `styles cached` | |

The splash only reports. It never fixes, installs or asks anything; that's `mill setup` and `mill doctor`. Steps 18–20 read what `milld` already knows from the snapshot. They don't lint or schedule anything themselves.

**Timing**

- **Cascade.** Rows appear 70 ms apart, so even an instant boot reads top to bottom.
- **Minimum.** The splash stays at least 1.2 s. It hands off only when both the last step is done and the minimum has passed.
- **Slow steps.** A step still working after 250 ms shows `[  ..  ]` with a spinner until it finishes:

```

  ≋ ミル · mill machine intelligence logistics layer
  起動中 booting...  0.61s

  [  OK  ] log.init            · ~/.local/state/mill/logs/tui.log
  [  OK  ] paths.ensure        · config + state dirs ok
  [  OK  ] tty.probe           · 124x34 · truecolor · en_US.UTF-8
  [  OK  ] config.load         · ~/.config/mill/init.lua + settings.lua
  [  OK  ] project.trust       · ~/code/app · trusted · .mill/mill.lua
  [ SKIP ] theme.apply         · default
  [  OK  ] audio.init          · soundset=millrace · vol=0.60 · voice=true
  [  OK  ] audio.load          · millrace · 起動準備
  [  OK  ] parts.load          · 部品 · 41 built-in · 23 from plugins
  [ WARN ] plugins.verify      · 8 plugins · lock ok · notion: auth expired (M6202)
  [  OK  ] agents.probe        · claude · codex · gemini · ollama
  [  OK  ] keymap.bind         · board + view bindings ready
  [  OK  ] socket.resolve      · ~/.cache/mill/milld.sock
  [  ..  ] daemon              · starting milld ⠹
```

- **Hand-off.** The log is released, the board draws (with the restored view), the startup voice says "mill" (§18.11), the screensaver's idle timer starts, and the TUI starts listening for daemon events.
- **Short or narrow terminals.** When rows don't fit, the oldest scroll off the top; the header and status line stay. Descriptions are cut with `…` and never wrap.

**Failure**

```

  ≋ ミル · mill machine intelligence logistics layer
  起動失敗 boot failed

  [  OK  ] log.init            · ~/.local/state/mill/logs/tui.log
  [  OK  ] paths.ensure        · config + state dirs ok
  [  OK  ] tty.probe           · 124x34 · truecolor · en_US.UTF-8
  [  OK  ] config.load         · ~/.config/mill/init.lua + settings.lua
  [  OK  ] project.trust       · ~/code/app · trusted · .mill/mill.lua
  [ SKIP ] theme.apply         · default
  [  OK  ] audio.init          · soundset=millrace · vol=0.60 · voice=true
  [  OK  ] audio.load          · millrace · 起動準備
  [  OK  ] parts.load          · 部品 · 41 built-in · 23 from plugins
  [ WARN ] plugins.verify      · 8 plugins · lock ok · notion: auth expired (M6202)
  [  OK  ] agents.probe        · claude · codex · gemini · ollama
  [  OK  ] keymap.bind         · board + view bindings ready
  [  OK  ] socket.resolve      · ~/.cache/mill/milld.sock
  [ FAIL ] daemon              · milld not found

  cause: error[M7004]: exec: "milld": executable file not found in $PATH
  fix:   make sure milld is on PATH or installed next to mill

                                                                          press q · ctrl+c to quit
```

- The splash freezes on the failed row. Below it, `cause:` shows the error in its short form with its code, and `fix:` shows the hint for that step. `press q · ctrl+c to quit` sits bottom right.
- **Keys.** During the splash, `q`, `esc` and `ctrl+c` quit, whether it's still booting or has failed. Every other key is ignored.
- **On quit,** the full error prints to stderr in the standard format (§29.2), and mill exits with its class's code (§17.2): 4 for the daemon steps, 6 for `paths.ensure`, 1 for `parts.load`.
- **WARN never blocks.** The board opens and the warning stays in `:messages` (§29.8). A config warning also shows under the board's header until it's fixed.

| Failed step | Code | Fix hint |
|---|---|---|
| `paths.ensure` | `M2001` | check that you can write to `~/.config/mill` and `~/.local/state/mill` |
| `parts.load` | `M0002` | mill's built-in parts are corrupt · reinstall or rebuild mill |
| `socket.resolve` | `M7002` | make sure `HOME` is set, or set `MILL_SOCKET` to a shorter path (sockets are limited to about 104 bytes on macOS) |
| `daemon` | `M7004` | make sure `milld` is on PATH or installed next to mill |
| `client.dial` | `M7001` | the daemon socket disappeared · try `mill daemon start` |
| `handshake` | `M7003` | version mismatch · `mill daemon restart`, or build mill and milld at the same version |
| `subscribe` | `M7006` | the daemon refused the event stream · check `~/.local/state/mill/milld.log` |

**First launch.** On a new machine, with no `init.lua` and no saved view, the same splash runs with SKIPs where there's nothing yet. `daemon` starts `milld` for the first time. Then, instead of an empty board, it hands off to first-run setup (§18.8):

```

  ≋ ミル · mill machine intelligence logistics layer
  起動中 booting...  1.24s

  [  OK  ] log.init            · ~/.local/state/mill/logs/tui.log
  [  OK  ] paths.ensure        · config + state dirs created
  [  OK  ] tty.probe           · 124x34 · truecolor · en_US.UTF-8
  [ SKIP ] config.load         · no init.lua yet (defaults)
  [ SKIP ] project.trust       · no .mill/ here
  [ SKIP ] theme.apply         · default
  [  OK  ] audio.init          · soundset=millrace · vol=0.60 · voice=true
  [  OK  ] audio.load          · millrace · 起動準備
  [  OK  ] parts.load          · 部品 · 41 built-in
  [ SKIP ] plugins.verify      · no plugins yet
  [  OK  ] agents.probe        · claude · codex found on PATH
  [  OK  ] keymap.bind         · board + view bindings ready
  [  OK  ] socket.resolve      · ~/.cache/mill/milld.sock
  [  OK  ] daemon              · started · pid 48213 · 38ms
  [  OK  ] client.dial         · connected · 1ms
  [  OK  ] handshake           · 接続 · mill-tui · milld 0.5.0
  [  OK  ] subscribe           · 受信中 · event stream open
  [ SKIP ] snapshot.parse      · no pipelines yet
  [ SKIP ] pipelines.lint      · no pipelines yet
  [ SKIP ] triggers.arm        · nothing to arm
  [ SKIP ] state.restore       · first run
  [  OK  ] renderer.warm       · styles cached

                                                   準備完了 ready · 1.38s · first run → mill setup
```

When setup finishes, the board opens. Every later launch goes straight from the splash to the board.

**Sound.** Each row plays its status sound as it appears (`boot_ok`, `boot_warn`, `boot_fail`; SKIP and `[  ..  ]` are silent). The sounds are short enough for the 70 ms cascade (Appendix A) and belong to the `interface` group, so muting interface sounds also mutes the splash. The startup voice plays once, at hand-off, never during the cascade.

**Same checks from the CLI.** `mill doctor` (§29.10) runs these steps plus its deeper checks, and prints the same `[ STATUS ] step · finding` rows without the cascade or sounds. `mill doctor --json` prints them as objects with `step`, `status`, `desc`, `code` and `ms`.

**Implementation.** `internal/surface/tui/splash.go` draws the splash and `splash_steps.go` holds the ordered step list, as in rex. Each step returns a status, a description and an error. The daemon spawn and the audio player can be swapped out in tests, so the hand-off, minimum time and failure freeze are tested without a real `milld`.



---

[← spec index](index.md)
