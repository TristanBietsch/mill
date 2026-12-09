# Pipeline format (agents)

Contract summary. Reference: [spec §7](../../spec/07-pipeline-format.md#7-pipeline-file-format), expressions in [spec §8](../../spec/08-expressions.md#8-expressions-and-templating), decision in [ADR-057](../DECISIONS.md#adr-057-mermaid-pipelines-with-lua-node-specs). User doc: [../../pipeline-format.md](../../pipeline-format.md). Code: [../modules/pipeline.md](../modules/pipeline.md).

## The pair

A pipeline is two files with the same name, side by side:

- `<name>.mmd`: a Mermaid flowchart. It is the only source of structure: nodes, shapes and every edge.
- `<name>.lua`: the spec file. It returns plain data with the pipeline's settings and one spec per diagram node, keyed by node ID. It never adds nodes or edges.

The id is the file name without `.mmd`, lowercase kebab-case (`M1210` otherwise). A `.mmd` with no `.lua` is `M2130`. A `.lua` with no `.mmd` is ignored.

## Where pipelines live

- Project: `.mill/pipelines/<name>.mmd` and `<name>.lua`.
- User: `~/.config/mill/pipelines/<name>.mmd` and `<name>.lua`.

Project scope shadows user scope. Commands that take a pipeline name look in the project directory first, then the user directory (`internal/surface/cli/local/pair.go`). A path to a `.mmd` file works too. Pipe expressions (1.x) save a pair with `--save`.

## The diagram (`.mmd`)

Line 1 is `%% mill: 1`. Line 2 is `flowchart TD` or `flowchart LR` (`graph` and `TB` read the same). mill reads a strict subset of Mermaid. Anything else is an error with line and column: `M2110` malformed, `M2111` outside the subset.

| Write | Means |
|---|---|
| `id[Label]`, `id(Label)` | A node. Needs a spec. Both shapes mean the same. |
| `id{Label}` | A branch. The part must have branch ports (`check`, `if`, `assert`), and every edge out needs a port label (`M3062`, `M3063`). |
| `id([Label])` | A start or an end. No spec (`M3064`). At most one start. |
| `a --> b` | `b` reads `a`'s items from port `out`. |
| `a -->\|port\| b` | `b` reads `a`'s `port`. The label is always a port of the source (`M3011`). |
| `a -.-> b` | `b` waits for `a` and reads nothing. Order only. |
| `subgraph id [Title]` … `end` | Validated and drawn. `mill run` refuses it (`M3065`) until sub-pipelines ship. |
| `%% text` | A comment. |

Not in v1: `&`, text edges, other arrows, `RL`, `BT`, other shapes, `classDef`, `style`, `click`, `%%{init}%%`. Each is `M2111`. Full rules: [§7.4](../../spec/07-pipeline-format.md#74-the-diagram).

## The spec file (`.lua`)

It runs in the data-only sandbox in `internal/luaapi`: only `string`, `table` and `math`, no `require`, `io`, `os` or `load`, with caps on instructions, memory and time. It returns one table with at most `pipeline` and `nodes`, holding strings, numbers, booleans and tables. Anything else, or a Lua error, is `M2120`. Lua never runs per item.

Keys mill reads today (`internal/luaapi/spec.go`):

| Table | Keys |
|---|---|
| `pipeline` | `description`, `inputs`, `outputs`, `budget` (`max_tokens`) |
| `nodes.<id>` | `uses` (required), `with`, `model`, `io` (`plain`/`text`), `mode` (`batch`/`each`), `concurrency`, `when`, `on_error` (`fail`/`continue`), `retry` (`max`, `backoff`, `on`), `timeout` |

Any other key is `M3001`. Spec only, not read yet: `tags`, `on` (triggers), `env`, `secrets`, `policy`, `defaults` on `pipeline`; `runner`, `workspace`, `cache`, `discard`, `output`, `env`, `destructive` on nodes. See [§7.2](../../spec/07-pipeline-format.md#72-pipeline-keys) and [§7.3](../../spec/07-pipeline-format.md#73-node-keys).

Built-in parts for `uses`: `sh`, `exec`, `agent`, `check`, `map`, `filter`, `if`, `assert`, `fail`, `noop`, `stdout`.

Every diagram node except a stadium needs a spec (`M3060`). Every spec needs a node (`M3061`).

## Edges

Edges live only in the diagram. `in`, `needs` and `edges` are not spec keys (`M3001`), and mill infers no edges. A node with several edges in reads their items in file order. With a start node, the run's items go to its successors. Without one, the first node with no edge in gets them. Every cycle is `M3020`.

## Expressions

`${{ … }}` holds CEL. A string that is one whole expression keeps its type. Variables: `inputs`, `item`, `items`, `nodes.<id>.item` and `.items`, plus the helpers in [§8](../../spec/08-expressions.md#8-expressions-and-templating). An expression may read `nodes.x` only when `x` is upstream in the diagram through any edge (`M3067`). Add `x -.-> node` to make it so.

## Validation (`mill validate`, alias `mill lint`)

Runs every check a run would, without running anything. Diagnostics carry file, line, column and a caret line, in text or `--json`. Warnings (`M3030`, `M3065`) never change the exit code unless `--strict` is given. Codes mill emits today are in `internal/errs/codes.go`. The full table is [§7.8](../../spec/07-pipeline-format.md#78-checks).

`M2101` (YAML parse error) and `M3021` (ambiguous input) are retired. Never reuse them.

## Versioning

The version is the diagram's first line, `%% mill: 1`. A higher number is `M2302`. New optional spec keys do not bump it. Changing a meaning does ([ADR-017](../DECISIONS.md#adr-017-additive-evolution)).

There is no layout sidecar. `mill render` lays the diagram out each time, and `mill fmt` prints it in canonical form ([§7.6](../../spec/07-pipeline-format.md#76-canonical-form-mill-fmt)).

## Examples

`examples/*.mmd` with a `.lua` each, for example `examples/hello.mmd` and `examples/demo.mmd`. Full worked pipeline: [§7.5](../../spec/07-pipeline-format.md#75-full-example) (`issue-to-pr`).
