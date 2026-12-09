# Quickstart

Build mill, write a two-step pipeline, look at it, run it, and pipe its output into `jq`. About five minutes. You need Go 1.27 and `jq`.

## 1. Build

```sh
git clone https://github.com/TristanBietsch/mill && cd mill
go install ./cmd/mill      # puts mill in $(go env GOPATH)/bin, usually ~/go/bin
mill --version
```

## 2. Start a pipeline

```sh
mkdir -p ~/scratch && cd ~/scratch
mill new hello             # writes .mill/pipelines/hello.mmd and hello.lua
```

A pipeline is two files: the diagram (`hello.mmd`, Mermaid) and the spec of each node (`hello.lua`, plain data). Replace them with this pair.

`.mill/pipelines/hello.mmd`:

```mermaid
%% mill: 1
flowchart TD
    who[make a name] --> greet[greet it]
```

`.mill/pipelines/hello.lua`:

```lua
return {
  pipeline = {
    outputs = { greeting = "${{ nodes.greet.item }}" },
  },
  nodes = {
    who = { uses = "sh", with = { run = [[echo '{"name":"mill"}']] } },
    greet = { uses = "sh", with = { run = [[jq -c '"hello, " + .name']] } },
  },
}
```

`mill edit hello` opens the diagram in `$EDITOR` and draws it again on every save; `mill edit hello --spec` opens the `.lua`.

## 3. Check and draw it

```sh
mill validate hello        # 1 file · 0 errors · 0 warnings
mill render hello
```

```
┌ who ──────────┐
│make a name    │
└───────┬───────┘
        │
        ▼
┌ greet ────────┐
│greet it       │
└───────────────┘
```

A mistake gets a code, the file, line and column, and a fix: rename `greet` in the `.lua` and `mill validate hello` says `error[M3060]: node "greet" has no spec`, pointing into the diagram. `mill explain M3060` explains it.

## 4. Run it

```sh
mill run hello                     # {"greeting":"hello, mill"}
mill run hello | jq -r .greeting   # hello, mill
```

On a terminal, `mill run` draws the diagram on stderr and repaints each node as it queues (`○`), works (`⠋`), finishes (`✓`), fails (`✗`), retries (`↻`) or is skipped (`–`). Items and outputs stay on stdout, so pipes stay clean. `NO_COLOR=1` or `--no-color` keeps the glyphs and drops the colors.

## 5. Feed it items

A pipeline is a filter: items in, items out, one JSON value per line. The run's items go to the first node with no edge in (or to the successors of a `start([start])` node, if the diagram has one). Make `who` pass them on by setting its `run` to `cat`:

```lua
    who = { uses = "sh", with = { run = "cat" } },
```

```sh
printf '{"name":"ann"}\n{"name":"bo"}\n' > names.jsonl
mill run hello --stdin < names.jsonl   # {"greeting":"hello, ann"}
```

`nodes.greet.item` is the first item; write `${{ nodes.greet.items }}` in `outputs` to get all of them.

## Next

- [pipeline-format.md](pipeline-format.md): every diagram form, every spec key, the checks and the commands.
- [examples/](../examples/README.md): branches (`check-and-branch`), retries and budgets (`retry-and-budget`), an agent (`nightly-vuln-sweep-lite`), and `demo`, which shows the live diagram.
- [spec §17](spec/17-cli.md#17-cli): the whole CLI.
