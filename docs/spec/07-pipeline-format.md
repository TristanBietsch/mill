## 7. Pipeline file format

A pipeline is two files with the same name, side by side:

- **`<name>.mmd`, the diagram.** A Mermaid flowchart. It is the only source of the pipeline's structure: which nodes exist, what shape each one is, and every edge between them. There is no other way to make or change a pipeline's structure: no GUI builder, no Lua pipeline DSL, no JSON or YAML form. Import and export move `.mmd` files (ADR-057).
- **`<name>.lua`, the spec.** A Lua file that returns plain data: the pipeline's settings and one spec per diagram node, keyed by the node's ID (§7.2, §7.3). It never adds nodes or edges.

```
%% mill: 1
flowchart LR
    who[who] --> greet[greet]
```

```lua
return {
  pipeline = { outputs = { greeting = "${{ nodes.greet.item }}" } },
  nodes = {
    who   = { uses = "sh", with = { run = "echo world" } },
    greet = { uses = "sh", with = { run = "sed 's/^/hello /'" } },
  },
}
```

Every node in the diagram needs a spec, and every spec needs a node (`M3060`, `M3061`). Stadium nodes are the exception: they are terminals and have no spec (§7.4).

### 7.1 Where pipelines live

- **Project pipelines:** `.mill/pipelines/<name>.mmd` and `<name>.lua` in a repo. Versioned with the code they act on. A project you haven't trusted (a fresh clone) has its pipelines listed but disarmed: no triggers, no manual runs, until `mill trust .` (§22).
- **User pipelines:** `~/.config/mill/pipelines/<name>.mmd` and `<name>.lua`.
- **Ad-hoc:** pipe expressions (§14, 1.x), optionally saved as the two files with `--save`.

A pipeline's id is its file name without `.mmd`: lowercase, kebab-case (`M1210` otherwise), unique within its scope. Project scope shadows user scope. A `.mmd` with no `.lua` next to it fails with `M2130`; a `.lua` with no `.mmd` is not a pipeline and is ignored by the library.

**The spec file is data.** `<name>.lua` runs in the data-only sandbox, trusted project or not (§19.5): no `require`, `io`, `os`, `load`, `dofile`, network or clock. It gets the `string`, `table` and `math` libraries and the base functions `assert`, `error`, `ipairs`, `next`, `pairs`, `select`, `tonumber`, `tostring`, `type` and `unpack`. Limits: 1,000,000 instructions, 32 MiB of memory, 2 seconds and a 1 MiB file. It must return one table with at most the keys `pipeline` and `nodes`, holding only strings, numbers, booleans and tables. A function or other value in the result, a Lua error, a limit hit, a key written twice in one table, a table that mixes list items with named keys, nesting deeper than 64 tables, or more than 100,000 values fails with `M2120` and the file, line and column. Lua is never run per item: expressions inside the values are CEL strings (`${{ }}`, §8), evaluated by mill as before.

Node IDs that are not Lua identifiers are written as `["keep-big"] = { … }`.

### 7.2 Pipeline keys

The `pipeline` table in the spec file. All keys are optional. **Ships** is the backend milestone that makes mill read the key ([milestones](../plans/backend/milestones.md)). Until then the key fails as `M3001` unknown key, so the §7.5 example does not load yet.

| Key | Ships | Meaning |
|---|---|---|
| `description` | M1 | One line. Shown in the library and `mill ls`. |
| `tags` | M5 | Free labels for filtering. |
| `on` | M4; `webhook` M7 | One or more triggers (§13). No triggers means manual or piped runs only. |
| `inputs` | M1: `type`, `description`, `default`; `from` M4 | Named inputs with a type, a default and a description. Passed with `--input` on the CLI, or bound from a trigger. |
| `outputs` | M1 | Named expressions that become the run's result. Written to stdout when the pipeline is used as a filter, and returned to callers (sub-pipelines, MCP, webhooks). |
| `env` | M3 | Environment variables for every node, added to the allowlisted base environment (§12.1). |
| `secrets` | M3 | The secret names this pipeline may use (§21). Anything not declared can't be resolved. |
| `budget` | M1 | Run limits (§15.5). In 1.0 the only key is `max_tokens`. |
| `policy` | M3 | Safety rules: which destructive capabilities the pipeline may use (`allow_destructive`), allowed runners, network rules, `fail_fast` (default `true`: cancel in-flight siblings when a node fails, §15.8), `priority` (default 0, §15.2). |
| `defaults` | M3 | Default `runner`, `retry`, `timeout`, `workspace` and `agent` settings for nodes. Without a `retry`, the default retry policy applies (§15.3). |

The format version is not a key: it is the diagram's first line, `%% mill: 1` (§7.4).

### 7.3 Node keys

One table per diagram node in the spec file's `nodes`. `in`, `needs` and `edges` are not keys: the diagram holds every edge (`M3001` if one is given). **Ships** as in §7.2.

| Key | Ships | Meaning |
|---|---|---|
| `uses` | M1 | Required. The part and capability: `sh`, `agent`, `http`, `assert`, `mcp:<server>/<tool>`, `part:<id>@<version>`. |
| `with` | M1 | Configuration for the part. Validated against the part's JSON schema. |
| `model` | M1 | Agent nodes only: the model (§11.1). Set the model once, in `model` or `with.model`: both, or `model` on a node that isn't an agent, is `M3004`. |
| `mode` | M1; `stream` M7 | `batch`, `each` or `stream` (§6.2). |
| `concurrency` | M1 | Max parallel node-runs in `each` mode. |
| `when` | M1 | Expression, evaluated once per node, not per node-run, so `item` is not readable (use `filter` to gate items). If false, the node is `skipped`. |
| `runner` | M6 (`pty`), M9 (`container`, `ssh`) | Where to execute (§12). |
| `workspace` | M3 | `inherit` (default), `git`, `temp`, or `none`. |
| `retry` | M1; `keep_workspace` M3 | `max`, `backoff`, `on` (exit codes, error classes or error codes: `exit:1`, `class:transient`, `code:M4201`), `keep_workspace`. Default: the policy in §15.3. |
| `timeout` | M1 | Wall-clock limit per node-run. |
| `cache` | M8 | `true`, or a key expression. Reuse output when the key matches. |
| `on_error` | M1 | The failure route: `fail` (default) or `continue`. `route` (send to the `error` port) arrives after 1.0. |
| `discard` | 1.x | Output ports whose items are dropped on purpose (`{ "false" }`). Until then, draw the port to an end node: `-->\|false\| done([done])`. |
| `output` | M3 | The schema the node's output items must match: the shorthand below, or a full JSON Schema table. |
| `env` | M3 | Environment variables for this node, added after the pipeline's `env` (§12.1). The only way a secret reaches an `sh` or `exec` process. |
| `destructive` | M3 | `true` marks this node as destructive: `--dry-run` skips it, and it needs `policy.allow_destructive` like a destructive part (§22). For `sh` and `exec` steps that push, post or delete. |
| `io` | M1 | For exec-style nodes: `envelope`, `plain` or `text` (§6.1). |

**Output shorthand.** `output` is usually written in a short form that mill turns into JSON Schema:

| Shorthand | Means |
|---|---|
| `"string"`, `"number"`, `"integer"`, `"bool"` | That JSON type |
| `{ "T" }` | A list of `T` |
| `{ field = T, … }` | An object with those fields, all required |
| `"T?"` | Optional (the field may be missing) |
| `{ enum = { "a", "b", "c" } }` | One of these values |

A table with `["$schema"]` or `type` at the top is read as full JSON Schema instead. For agents, this schema is what mill asks the agent to write (§11.3).

### 7.4 The diagram

mill reads a strict subset of Mermaid's flowchart syntax. Anything outside it is an error with its line and column (`M2111`), never ignored. A malformed line is `M2110`.

```
%% mill: 1                              version line, required, first
flowchart TD                            or: graph; direction TD, TB (= TD) or LR
    %% a comment                        %% comments on their own line (after a statement: M2110)
    fetch[Fetch feeds]                  rect: a node
    sum(Summarize)                      rounded: a node, same meaning as rect
    ok{Tests pass?}                     diamond: a branch
    start([start])                      stadium: a terminal (start or end)
    start --> fetch --> sum             edge; chains are allowed
    ok -->|true| sum                    labeled edge: the source's port
    fetch -.-> ok                       dotted edge: order only
    subgraph notify [Notify]            subgraph: a sub-pipeline
        slack[Slack]
    end
```

**Version line.** The first line is `%% mill: 1`. Missing, it is `M2110`; a higher number is `M2302` (the file needs a newer mill).

**Node IDs** match `^[A-Za-z0-9][A-Za-z0-9_]*(-[A-Za-z0-9_]+)*$`: a single `-` may join two parts (`keep-big`), so `a-->b` reads as an edge. `end`, `graph`, `flowchart` and `subgraph` are reserved in any case. A node's shape and label are written once, at the node's first appearance; later mentions use the bare ID. Label text is free text, or a `"quoted string"` when it holds `"`, brackets, braces, parentheses or `|`, or ends with `/`, `\`, or `-`. A bare first mention (`fetch`) is a rect labeled with its ID. A label is display only; specs are keyed by ID.

**Shapes.**

| Shape | Syntax | Meaning |
|---|---|---|
| rect | `id[Label]` | A node. Needs a spec. |
| rounded | `id(Label)` | A node, same as rect. Pick it for looks. |
| diamond | `id{Label}` | A branch. Its spec must use a part with branch ports (`check`, `if`, `assert`; later `switch`), and every solid edge out of it carries a port label. A branch part in a non-diamond node, or a non-branch part in a diamond, is `M3063`. |
| stadium | `id([Label])` | A terminal. No spec (`M3064` if one is given). A **start** has outgoing edges only, solid and unlabeled (a dotted edge out of it is `M3064`, a label `M3011`): the run's input items (from `--stdin` or the trigger) go to its successors. A successor that also has other incoming edges is skipped like any node when all of those inputs are skipped: the start adds the run's items, it never keeps a node alive. An **end** has incoming edges only and marks where branches finish; it does nothing at run time. A diagram has at most one start. A stadium with edges both in and out is `M3064`. |
| subgraph | `subgraph id [Title]` … `end` | A sub-pipeline: its nodes and their specs are part of this file. Parsed, validated and drawn; `mill run` refuses a pipeline with a subgraph (`M3065`) until the `pipeline` part ships (§10.3). |

**Edges.**

| Edge | Meaning |
|---|---|
| `a --> b` | `b` reads `a`'s items from its default port (`out`). |
| `a -->\|port\| b` | `b` reads `a`'s `port` (`true`, `false`, `else`, …). The label must be a port of `a`'s part (`M3011`). |
| `a -.-> b` | `b` waits for `a` and reads nothing from it (order only). A label on a dotted edge is `M2111`. |

A node with several incoming edges reads their items concatenated, in the order the edges appear in the file. A node with no incoming edge is a source: with a start node it is an orphan (`M3022`); without one, the first source in file order gets the run's input items and the others none.

**No hidden edges.** A node's expressions may read `nodes.x` only when `x` is upstream of it in the diagram, through any kind of edge (`M3067`). The diagram shows every dependency.

**Cycles.** Every cycle in the diagram is an error (`M3020`). Repeating work happens inside one node (`agent.loop`, §10.4).

**Not in v1.** `&` (`a --> b & c`), text edges (`a -- text --> b`), other arrows (`==>`, `--o`, `--x`, `<-->`), the `RL` and `BT` directions, other shapes, `classDef`, `class`, `style`, `linkStyle`, `click`, `:::`, front matter and `%%{init}%%` directives, other diagram types, a header with no direction, `;` separators, `@{ }` node data, markdown strings, a second shape on a later mention, nested subgraphs, edges to or from a subgraph, a subgraph title outside brackets, and mentioning an outer node inside a subgraph block. Each is `M2111` with its line and column.

### 7.5 Full example

`issue-to-pr.mmd`:

```
%% mill: 1
flowchart TD
    ws[worktree]
    plan[plan]
    scope{in scope?}
    hand-back[comment on the issue]
    build[implement until green]
    review[review]
    pr[draft PR]
    ping[ping Slack]
    ws --> plan
    plan --> scope
    scope -->|out| build
    scope -->|else| hand-back
    build --> review
    review --> pr
    pr --> ping
```

`issue-to-pr.lua`:

```lua
return {
  pipeline = {
    description = "Turn a labeled GitHub issue into a tested, reviewed draft pull request.",
    tags = { "code", "github" },
    on = {
      webhook = {
        path = "/github", verify = "github-hmac", secret = "GITHUB_WEBHOOK_SECRET",
        filter = '${{ event.action == "labeled" && event.label.name == "agent" }}',
      },
    },
    inputs = {
      issue = { type = "object", from = "${{ event.issue }}" },
      repo  = { type = "string", default = "~/code/app" },
    },
    secrets = { "GITHUB_TOKEN", "GITHUB_WEBHOOK_SECRET", "SLACK_TOKEN" },
    budget = { max_tokens = 2000000 },   -- max_cost_usd, max_wall, max_agents: after 1.0
    policy = { allow_destructive = { "git.push", "gh.pr", "gh.comment" } },  -- anything destructive not listed fails validation
    defaults = {
      agent = { id = "claude", model = "sonnet" },
      retry = { max = 2, on = { "class:transient", "class:rate_limited" } },
    },
    outputs = { pr_url = "${{ nodes.pr.item.url }}" },
  },

  nodes = {
    ws = {
      uses = "git.worktree",       -- its items carry the workspace on to build (§6.4)
      with = { repo = "${{ inputs.repo }}", branch = "mill/issue-${{ inputs.issue.number }}" },
    },

    plan = {
      uses = "agent",
      model = "opus",
      with = {
        effort = "high",
        prompt = [[
Issue #${{ inputs.issue.number }}: ${{ inputs.issue.title }}
${{ inputs.issue.body }}
Write an implementation plan. Do not edit code.]],
      },
      output = { plan = "string", files = { "string" }, risk = { enum = { "low", "medium", "high" } } },
    },

    scope = {
      uses = "assert",
      with = {
        that = '${{ nodes.plan.item.risk != "high" && size(nodes.plan.item.files) <= 8 }}',
        ["else"] = "route",        -- out-of-scope plans go to the `else` port
      },
    },

    ["hand-back"] = {
      uses = "handoff",
      with = {
        to = "gh.comment",
        issue = "${{ inputs.issue.number }}",
        body = [[
mill stopped before writing code: the plan is high risk or touches more than 8 files.
${{ nodes.plan.item.plan }}]],
      },
    },

    build = {
      uses = "agent.loop",
      with = {
        prompt = "Implement this plan:\n${{ nodes.plan.item.plan }}",
        ["until"] = { sh = "make check" },
        max_iters = 3,
      },
    },

    review = {
      uses = "agent.review",
      with = { agent = { id = "codex" }, diff = "${{ nodes.build.item.diff }}" },
    },

    pr = {
      uses = "gh.pr",
      when = '${{ nodes.review.item.verdict == "approve" }}',
      with = {
        draft = true,
        title = "fix: ${{ inputs.issue.title }} (#${{ inputs.issue.number }})",
        body = "${{ nodes.plan.item.plan }}",
      },
    },

    ping = {
      uses = "mcp:slack/send_message",
      with = { channel = "#dev", text = "Draft PR ready: ${{ nodes.pr.item.url }}" },
    },
  },
}
```

Nothing in this pipeline waits. An out-of-scope plan becomes a comment on the issue and that branch ends. A person deals with it on GitHub, and relabeling the issue starts a fresh run. The PR is opened as a draft, so merging stays where it belongs: with people, outside mill.

### 7.6 Canonical form (`mill fmt`)

`mill fmt` rewrites a `.mmd` in one canonical form, so the same graph always prints the same bytes and diffs show only real changes. Parsing the output gives the same graph, and formatting it again changes nothing.

1. The version line, any comments that follow it, then the header: `flowchart`, a space, `TD` or `LR` (`graph` becomes `flowchart`, `TB` becomes `TD`).
2. Each node declared once, with its shape and label, in order of first appearance, indented four spaces. A bare node prints as `id[id]`. A label is quoted when it needs quotes (§7.4) or starts or ends with a space, `/`, `\` or `-`.
3. Then the edges, one per line, in file order within the scope that holds both ends (the file, or the innermost subgraph): chains are split, arrows have one space on each side, labels have no inner spaces (`-->|true|`).
4. A subgraph keeps its place; its nodes and its internal edges go inside it, indented four more spaces.
5. Comments stay above the statement that followed them. Blank lines collapse to none; trailing spaces go; the file ends with one newline.

`mill fmt` never touches the spec file. Writing a graph back to `.mmd` (`mill new`, `mill import`) goes through the same printer.

### 7.7 Validation (`mill validate`)

`mill validate` (alias `mill lint`) parses both files and runs the checks in §7.8: Mermaid syntax and the v1 subset; every node has a spec and every spec a node; unknown IDs, keys, parts, ports or versions; unlabeled edges out of a diamond; orphan and unreachable nodes; cycles; references to nodes that are not upstream; human-input parts; type mismatches between a node's declared `output` and a consumer's expectations; secrets used but not declared; policy violations (for example a destructive part like `git.push` that `policy.allow_destructive` doesn't list); runners not allowed by policy. It exits non-zero with file:line:column diagnostics, each with a caret line under the source, in text or `--json`. `mill validate --fix` applies the safe fixes.

Fed from a pipe (`cat p.mmd | mill validate`), it checks the diagram only, unless `--spec <file>` names the spec file (§14).

### 7.8 Checks

| Code | Severity | Check | Quick fix |
|---|---|---|---|
| `M2110` | error | Mermaid syntax error: a malformed line, an unclosed shape, a stray or missing `end`, a missing version line | |
| `M2111` | error | Mermaid feature outside the v1 subset (§7.4) | |
| `M2120` | error | The spec file failed in the sandbox, or returned something other than plain data | |
| `M2130` | error | The `.mmd` has no `.lua` next to it | |
| `M2302` | error | The version line asks for a newer mill | |
| `M3001` | error | Unknown key in a spec, a node or its `with` (including `in`, `needs` and `edges`) | Rename to the closest key · remove it |
| `M3002` | error | Required setting missing | Add it with a placeholder |
| `M3003` | error | Placeholder `‹…›` not filled | |
| `M3004` | error | A setting has a value mill can't use: `mode` not `batch` or `each`, `concurrency` without `mode = "each"`, `model` on a non-agent node or set twice, a bad `on_error`, `retry`, `timeout` or `budget` value | Use one of the values the message names |
| `M3010` | error | Unknown part or version | Closest part id · `mill plugin add` for a known plugin |
| `M3011` | error | Edge label is not a port of the source node's part | Closest port |
| `M3012` | error | Unknown node in an expression | Closest node id |
| `M3013` | error | Unknown input `inputs.<name>` | Declare the input |
| `M3014` | error · warning | Unknown field on a node's output: error when the producer declares `output`, warning when it doesn't | Closest field · add the field to the producer's `output` |
| `M3020` | error | Cycle in the diagram | Remove the closing edge |
| `M3022` | error | Orphan: a node with no incoming edge in a diagram that has a start node, or a node with no edges at all in a diagram with more than one node | Connect after the nearest node · delete |
| `M3023` | warning | A data part's result is used by nothing and isn't in `outputs` | Add to `outputs` |
| `M3024` | error | Unreachable: only fed by dotted edges, a handoff, a `fail`, an end node, or a port that never emits | Reconnect to the nearest upstream |
| `M3030` | warning | Branch port not read (`false`, `else`, `case.*`, `default`, `exhausted`): no edge out of it and no expression reads the node, so items there are dropped. The `error` port joins the check with `on_error = "route"` (1.x) | Connect it to a node · draw it to an end node to drop the items on purpose (`-->\|false\| done([done])`) |
| `M3031` | error | Edge out of a `handoff` or `fail` | Move the edge to the handoff's upstream |
| `M3032` | warning | `merge` with fewer than two inputs | Replace with a direct edge |
| `M3033` | hint | A dotted edge to a node that is already downstream | Remove it |
| `M3040` | error | `loop` without `max_iters` | Add `max_iters = 3` |
| `M3050` | error | A trigger setting is invalid: a cron schedule without 5 fields (or `@every`), a webhook path without a leading `/` | |
| `M3060` | error | A diagram node has no spec | Add a stub spec |
| `M3061` | error | A spec has no node in the diagram | Closest node id · remove the spec |
| `M3062` | error | An edge out of a diamond has no label | Label it with an unused port |
| `M3063` | error | Shape and part disagree: a branch part in a non-diamond node, or a non-branch part in a diamond | Change the shape |
| `M3064` | error | A stadium node has a spec, has edges both in and out, or there is more than one start | Remove the spec · change the shape |
| `M3065` | warning · error | The diagram has a subgraph: a warning on validate, an error on run, until the `pipeline` part ships | |
| `M3067` | error | An expression reads `nodes.x` but `x` is not upstream in the diagram | Add a dotted edge `x -.-> node` |
| `M3101` | error | Expression type mismatch (§29.4) | |
| `M3102` | error | The target needs fields the source doesn't produce (for example `agent.judge` gets items with no candidates) | |
| `M3103` | error | A part that needs a workspace (`gh.pr`, `git.commit`, `git.push`, `git.diff`, a code-changing agent) gets items with none upstream | Insert `git.worktree` before the first node that needs it |
| `M3110` | warning | Fields of an agent's result are used, but the agent declares no `output` | Declare `output` from the fields used |
| `M3111` | error | Agent prompt empty | |
| `M3112` | warning | Agent in `each` mode with no `concurrency` and no `budget.max_agents` | Set `concurrency = 2` |
| `M3201` | error · warning | The pipeline runs agents but has no `budget`: error when it has any automatic trigger (anything but `manual`), warning when it only runs by hand | Add a medium budget |
| `M3202` | warning | `budget.max_agents` is lower than a fanout's width, so candidates run one after another | Raise `max_agents` |
| `M3203` | error | Runner not allowed by `policy.allowed_runners` | Use an allowed runner · allow it (policy fix) |
| `M3204` | error | Destructive part not in `policy.allow_destructive`, including a handoff's `to` part | Allow it (policy fix) |
| `M3205` | hint | `allow_destructive` lists a part no node uses | Remove it |
| `M3206` | error | The part waits for a person: its manifest declares `interactive` (hands-off, §2) | Replace with a `handoff` |
| `M3207` | warning | A code-changing node runs with `workspace = "none"` (writes the main checkout; needs a confirmation on first run, §22) | `workspace = "git"` |
| `M3208` | warning | The estimated worst case per run is over `budget.max_cost_usd` or `max_wall`, so the run will be cancelled before it finishes | Raise the budget · lower `max_iters` or the fanout |
| `M3301` | warning | A trigger binds an event field its event doesn't have | Closest field |
| `M3302` | error | A required input has no default and no trigger fills it (a cron run couldn't start) | Add a default |
| `M9201` | error | Secret used but not declared | Declare it |
| `M9202` | warning | Secret declared but not set on this machine | `help: mill secrets set <NAME>` |
| `M9203` | hint | Secret declared but never used | Remove it |

**Safe and policy fixes.** A fix is safe when it only completes what you already wrote (a typo with one close match, a missing `max_iters`, a budget preset, declaring a secret you reference). A fix that **widens what the pipeline may do** (adding a part to `policy.allow_destructive`, allowing a runner) is never applied by `mill validate --fix`: you apply it one at a time with `mill validate --fix --code M3204 --node pr` (§17.1).

A pipeline with validation errors keeps its triggers disarmed and can't be run until it passes. Warnings never block.

Retired with YAML pipelines (ADR-057), never reused: `M2101` YAML parse error and `M3021` ambiguous input. `M3041` and `M3042` (loop borders) return with the generic `loop` part in 1.x.


---

[← spec index](index.md)
