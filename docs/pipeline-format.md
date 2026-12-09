# Pipeline format

A mill pipeline is two files with the same name, side by side:

- `<name>.mmd` is a Mermaid flowchart. It holds the steps (nodes) and how items flow between them (edges).
- `<name>.lua` is the spec file. It holds each node's settings and the pipeline's inputs, outputs and budget. It returns plain data.

The name comes from the file name (`issue-to-pr.mmd` is `issue-to-pr`). A `.mmd` with no `.lua` next to it fails with `M2130`. The full reference is [spec §7](spec/07-pipeline-format.md#7-pipeline-file-format); this page is the working summary of what mill reads today.

## A first pair

`hello.mmd`:

```mermaid
%% mill: 1
flowchart LR
    who[who] --> greet[greet]
```

`hello.lua`:

```lua
return {
  pipeline = {
    description = "Two sh steps and an output.",
    outputs = { greeting = "${{ nodes.greet.item }}" },
  },
  nodes = {
    who = { uses = "sh", with = { run = [[echo '{"name":"mill"}']] } },
    greet = { uses = "sh", with = { run = [[jq -c '"hello, " + .name']] } },
  },
}
```

```sh
mill validate hello.mmd     # 1 file · 0 errors · 0 warnings
mill render hello.mmd       # the diagram as box-drawing text
mill run hello.mmd | jq .greeting
```

## The diagram (`.mmd`)

The first line is the version line, `%% mill: 1` (missing: `M2110`; newer: `M2302`). The second is `flowchart TD` or `flowchart LR` (`graph` and `TB` are read as the same). mill reads a strict subset of Mermaid; anything else is an error with its line and column (`M2110` malformed, `M2111` outside the subset).

| Write | Means |
|---|---|
| `id` or `id[Label]` | a node. The ID is what the spec file keys on: letters, digits, `-`, `_`. |
| `id(Label)` | a node with round corners; same meaning |
| `id{Label}` | a branch: its part must have branch ports (`check`, `if`, `assert`), and every edge out of it needs a label (`M3062`, `M3063`) |
| `id([Label])` | a start or an end. No spec (`M3064` if given). At most one start. |
| `a --> b` | items flow from a's `out` port to b |
| `a -->\|false\| b` | items flow from a's `false` port to b. A label is always a port of the source (`M3011`). |
| `a -.-> b` | b waits for a; no items flow |
| `a --> b --> c` | a chain: two edges |
| `subgraph id [Title]` … `end` | a group. `validate` and `render` accept it; `run` refuses it (`M3065`) until sub-pipelines ship. |
| `%% text` | a comment; `mill fmt` keeps it above the line that follows |

Not in the subset: `a --> b & c`, `-- text -->`, `RL`, `BT`, `==>`, other shapes, `classDef`, `style`, `click`.

With a start node, the run's input items (`--stdin` or a trigger) go to the start's successors. A successor that also has other edges in is skipped like any node when all of those inputs are skipped: the start only adds items. Without a start, the first node with no edge in gets them.

A node with several edges in reads their items one after the other, in the order the edges appear in the file.

Every cycle is an error (`M3020`); repeat work inside a node instead.

`mill fmt -w file.mmd` rewrites a diagram in canonical form: the version line, the header, nodes with their shapes, then edges, four-space indent.

## The spec file (`.lua`)

The file runs in a data-only Lua sandbox: `string`, `table`, `math` and safe base functions such as `pairs` and `tostring`, no `require`, `io`, `os` or `load`, capped at 1,000,000 instructions, 32 MiB and 2 seconds. It must return one table with at most the keys `pipeline` and `nodes`, holding strings, numbers, booleans and tables. Anything else, or a Lua error, is `M2120` with its line and column. Lua is never run per item: expressions are CEL strings that mill evaluates.

### `pipeline`

| Key | Type | Meaning |
|---|---|---|
| `description` | string | one line for listings |
| `inputs` | table | `name = { type = "string"\|"number"\|…, default = …, description = "…" }`; passed with `--input name=value` |
| `outputs` | table | `name = "${{ expression }}"`; printed as one JSON object when the run is done |
| `budget` | table | `{ max_tokens = "500k" }`: a run over it stops with `M4101`, exit 9 |

### `nodes`

One entry per diagram node except the stadiums, keyed by node ID (write `["my-node"] = { … }` for an ID with a dash). Every node needs a spec (`M3060`) and every spec a node (`M3061`).

| Key | Type | Meaning |
|---|---|---|
| `uses` | string, required | the part: `sh`, `exec`, `agent`, `check`, `map`, `filter`, `if`, `assert`, `fail`, `noop`, `stdout` |
| `with` | table | the part's arguments (`run`, `argv`, `prompt`, `expr`, `cond`, …); string values may hold `${{ }}` |
| `model` | string | for an agent node: the same as `with.model` |
| `io` | string | how a process sees items: `"plain"` (one JSON value per line) or `"text"` (raw lines); see [spec §6.1](spec/06-data-model.md#6-data-model-items-artifacts-workspaces) |
| `mode` | string | `"each"` runs the node once per item; default `"batch"` |
| `concurrency` | number | live node-runs of an `each` node (default 4) |
| `when` | string | `"${{ … }}"`: false skips the node for the whole run |
| `on_error` | string | `"continue"` lets the run go on past this node's failure |
| `retry` | table | `{ max = 3, backoff = "fixed(200ms)", on = { "exit:7", "class:transient" } }` |
| `timeout` | string | `"10s"`, `"30m"`; default 30 minutes, 2 hours for an agent |

An unknown key is `M3001`; `in`, `needs` and `edges` are not keys: edges live in the diagram.

### Expressions

`${{ }}` holds a CEL expression ([spec §8](spec/08-expressions.md#8-expressions-and-templating)): `inputs.name`, `item`, `items`, `nodes.<id>.item` and `.items`, and the helpers. An expression may read `nodes.x` only when `x` is upstream of the node in the diagram (`M3067`); add a dotted edge `x -.-> node` to make it so.

## Checking

`mill validate` (alias `mill lint`) runs every check a run would, without running anything, and exits with the first error's code (spec §17.2). Warnings (`M3030` a branch port nothing reads, `M3065` a subgraph) never change the exit code unless `--strict` is given. `--json` prints one document on stdout.

```sh
mill validate triage                         # a name: .mill/pipelines, then ~/.config/mill/pipelines
mill validate a.mmd b.mmd --strict --json
cat p.mmd | mill validate                    # the diagram alone
cat p.mmd | mill validate --spec p.lua       # the diagram and its spec
```

`mill validate --fix` applies the safe fixes in place: a typo in a key, a part name or an expression's node or input that has exactly one close match. It says each change on stderr (`fixed M3010 p.lua:4:16: "stdot" → "stdout"`) and checks again until nothing is left to fix. `--code M3010` and `--node build` limit it to one code or one node. A typo with two close matches is reported and left alone.

Every code has a page: `mill explain M3062`. The full list is [spec §7.8](spec/07-pipeline-format.md#78-checks). `M2101` (YAML parse error) and `M3021` (ambiguous input) are retired with the YAML format and never reused.

## Commands that work on pipelines

| Command | Does |
|---|---|
| `mill new <name> [--from template:<id>\|pipeline:<p>] [--scope project\|user]` | writes a pair that passes validate into `.mill/pipelines/` (or `~/.config/mill/pipelines/`): the `blank` template, the `branch` template, or a copy of a pipeline you have; a taken name is `M2205` |
| `mill edit <pipeline> [--spec]` | `$VISUAL` or `$EDITOR` on the `.mmd` (or the `.lua`); when the editor exits, if you saved, the diagram and its problems are drawn on stderr. Nothing is drawn while the editor runs, so a full-screen editor keeps its screen. An editor that cannot start or fails is `M1313` (exit 1) |
| `mill fmt [-w] <file\|->` | the diagram in canonical form |
| `mill render <pipeline\|file\|-> [--width N] [--no-color]` | the diagram as text: the terminal's width, else `$COLUMNS`, else 80; on a terminal, a diagram bigger than the screen opens in a viewport (arrows or `hjkl`, `q`) |
| `mill render <run> [--store dir]` | the diagram a run used, with each node's state; the run id or its first few characters. Every run keeps a copy of its pair in its run directory, so a later edit does not change it. |
| `mill import <file.mmd> [--spec f.lua] [--scope …]` | validates the pair and copies it into the pipelines directory |
| `mill export <pipeline> [--dir d]` | writes the pair to a directory |
| `mill run <pipeline\|file>` | runs it; on a terminal the diagram is drawn on stderr and repainted as nodes queue, work, retry, finish or fail; items stay on stdout |

Every command answers `--help` (or `-h`), and `mill help <command>` does the same.

`render`, `validate` and `fmt` read the diagram from stdin when given `-`, or when no file is given and stdin is a pipe or a redirected file. A terminal, `/dev/null` or a socket (ssh, `docker -i`) is never read. `mill run` reads the pipeline only from a file: its stdin carries items (`--stdin`).
