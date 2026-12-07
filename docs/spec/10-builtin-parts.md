## 10. Built-in parts catalog

All built-ins use the public parts protocol (§9.3) and can be replaced.

### 10.1 Execution
| Part | What it does |
|---|---|
| `sh` | Run a shell command. stdin = input items (per `io`), stdout = output items. Non-zero exit fails the node unless `ok_codes` includes it. Unix runs `/bin/sh -c`; `shell = "bash"` (or any argv prefix) changes it. On Windows it uses `sh.exe` from Git for Windows, and fails with a clear error suggesting `exec` or `shell = "pwsh"` when that's missing. |
| `exec` | Like `sh` but with an argv list (`with.argv`) and no shell. Safer for templated arguments. Takes `dir` and `ok_codes` like `sh`. |
| `check` | Run a command as a pass/fail test: `with.sh` (a shell command) or `with.argv`, plus `dir` and `ok_codes`. Output: one item `{passed, exit_code, output}` (the last 64 KiB of combined output) on the `true` or `false` port. A command that fails is a result, not a node failure; only a command that cannot start fails the node. `with.sh` cannot contain `${{ item… }}` (compile error `M3101`): item data in a shell script is injection; use `argv` or the `exec` part. Drawn as a diamond. |
| `lua` | Sandboxed Lua transform over items. |

### 10.2 Data
| Part | What it does |
|---|---|
| `map` | Apply an expression to each item: `with.expr` is a value or a mapping of values, evaluated with `item`. The item's files and workspace stay with the result. |
| `filter` | Keep items where `with.where` is true. A value that is not true or false is an error. |
| `reduce` | Fold items into one. |
| `sort`, `uniq`, `take`, `skip`, `batch` | Stream utilities. `batch` groups N items or by time window. |
| `merge` | Combine streams: `all` (wait for every input), `any` (first arrival), `zip`, `concat`. |
| `split` | Explode a list field into separate items. |
| `jq` | Run a jq program (built in, no external jq required). |
| `template` | Render text or files from a template and items. |
| `parse` | JSON, YAML, CSV, XML, HTML (CSS selectors), Markdown front-matter. |

### 10.3 Control flow
| Part | What it does |
|---|---|
| `if` | Route each item to the `true` or `false` port by `with.cond`. It has no `out` port. Drawn as a diamond. |
| `switch` | Route by expression to `case.<name>` ports, with `default`. Drawn as a diamond. Comes later. |
| `loop` | Re-run its body until a condition holds or `max_iters` (required, `M3040`) is reached. The last try's output leaves on `out` when `until` held, or on `exhausted` when it didn't. 1.x: every cycle in a diagram is an error (`M3020`), so how a loop names its body is decided when the part is built (ADR-057). Until then, repeating work lives inside one node (`agent.loop`, §10.4). |
| `assert` | Check an expression on each item. `["else"] = "fail"` (default) fails the node and shows the expression and its values in the error; `"route"` sends the item to the `else` port; `"drop"` discards it. Drawn as a diamond. |
| `handoff` | Pass work to a person or another tool through any part (`gh.comment`, `mcp:slack/send_message`, `linear.issue.create`, an external session manager…), record where it went as the node's output, and end that branch. mill never waits for the answer. |
| `wait` | Sleep, or wait until a given time. |
| `pipeline` | Run another pipeline as a sub-pipeline. Its `outputs` become items. Drawn as a Mermaid subgraph (§7.4). Not built yet: `mill validate` warns and `mill run` refuses a pipeline with a subgraph (`M3065`). |
| `fail`, `noop` | Explicit failure (`with.message`); placeholder that passes items through. |

**Branches are diamonds.** A node whose part has branch ports (`check`, `if`, `assert`, later `switch`) is drawn as a diamond, and every edge out of it is labeled with one of its ports (`M3062`, `M3063`, §7.4). A port with no edge drops its items, with a warning unless the node lists it in `discard` (`M3030`).

A fix-until-green step with a branch on the result. The repeat happens inside `fix`; the diagram has no edge back:

```
%% mill: 1
flowchart LR
    ws[worktree]
    fix[fix until green]
    test{tests pass?}
    pr[draft PR]
    give-up[open an issue]
    ws --> fix --> test
    test -->|true| pr
    test -->|false| give-up
```

```lua
return {
  pipeline = { policy = { allow_destructive = { "gh.pr", "gh.issue" } } },
  nodes = {
    ws          = { uses = "git.worktree", with = { repo = "." } },
    fix         = { uses = "agent.loop", with = { prompt = "Fix the failing test.", ["until"] = { sh = "make check" }, max_iters = 3 } },
    test        = { uses = "check", with = { sh = "make check" } },
    pr          = { uses = "gh.pr", with = { draft = true } },
    ["give-up"] = { uses = "handoff", with = { to = "gh.issue" } },
  },
}
```

### 10.4 Agents (see §11)
| Part | What it does |
|---|---|
| `agent` | Run one agent, unattended. |
| `agent.fanout` | Same task × N agents, models or seeds, each in its own workspace. |
| `agent.judge` | Compare candidate items against a rubric and pick one (or rank them). |
| `agent.review` | Independent review by an agent that never saw the producer's session. Verdict plus comments. |
| `agent.loop` | Run an agent until a check passes, feeding each failure back in. |
| `agent.extract` | Cheap headless pass that turns free text into JSON matching a schema. |

### 10.5 Code and git
| Part | What it does |
|---|---|
| `git.worktree` | Create a branch and worktree for the run or for each item. |
| `git.commit`, `git.push` | Commit and push the workspace. Uses the user's existing signing setup; never bypasses it. |
| `git.diff` | Diff a workspace against its base, as an artifact and as structured data. |
| `gh.pr`, `gh.issue`, `gh.comment` | GitHub operations (through the `gh` CLI or the API with a token). |
| `gl.mr` | GitLab equivalent (part, not built in at v1). |

### 10.6 I/O and network
| Part | What it does |
|---|---|
| `http` | Any HTTP request. Response becomes the item. Pagination helpers. |
| `openapi` | Generated nodes from an OpenAPI spec. |
| `mcp` | Call a tool on an MCP server. |
| `file.read`, `file.write`, `file.append`, `file.glob` | Local files inside allowed roots. |
| `stdin`, `stdout` | Pipeline-level pipe endpoints (§14). |
| `notify` | Desktop notification, terminal bell or sound. |
| `n8n.call`, `zapier.call` | Call an n8n webhook or a Zapier Catch Hook, optionally waiting for a callback (§23). |


---

[← spec index](index.md)
