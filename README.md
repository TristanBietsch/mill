# ≋ mill

mill (Machine Intelligence Logistics Layer) is a terminal-native pipeline engine for agents, code and automations. You describe a pipeline as a graph of steps: agent calls, shell commands, HTTP requests, MCP tools, checks, branches, loops. A local daemon runs it by hand, on a schedule, or when something happens.

Two binaries: `mill` (CLI and TUI) and `milld` (daemon). A pipeline is two text files in git: a Mermaid flowchart (`<name>.mmd`) for the steps and edges, and a Lua file (`<name>.lua`) that returns each step's settings as plain data. Run history is an append-only event log. Every step is a filter: items in, items out, so mill pipes into `jq`, `grep` and other pipelines.

mill is hands-off. A run never waits on a person. Decisions inside a run are made by checks, judges and policies. Work that needs a human is handed off (an issue, a message, a ticket) and that branch ends.

It is built to sit next to [rex](https://github.com/tristanbietsch/rex): rex holds the agent sessions that need you, mill runs the work that needs no one. mill does not depend on rex.

## Status

Early and unreleased. Only the `mill` CLI exists: `run`, `validate` (alias `lint`), `render`, `fmt`, `new`, `edit`, `import`, `export` and `explain`. Runs happen in-process on your machine. There is no daemon, no TUI and no triggers yet, so scheduled runs go through cron. Pipelines use the Mermaid and Lua format described in [docs/pipeline-format.md](docs/pipeline-format.md). Start with the [quickstart](docs/quickstart.md) or the [examples](examples/README.md). What comes next is in the [roadmap](docs/spec/28-roadmap.md#28-roadmap).

Source: [github.com/TristanBietsch/mill](https://github.com/TristanBietsch/mill). Once released it installs with `brew install tristanbietsch/tap/mill` (Homebrew's own `mill` formula is an unrelated Scala build tool).

## What it looks like

Works today:

```sh
mill validate examples/hello.mmd && mill render examples/hello.mmd
mill run examples/hello.mmd | jq .greeting
```

Planned, not built:

```sh
mill run release-notes --input tag=v1.4.0 --json | jq -r .outputs.markdown > NOTES.md
mill pipe 'sh "git log --since=1.week --pretty=%s" | agent claude/haiku "Write a weekly update" | stdout'
mill status    # ≋ 1 failed · 1 retrying · 1 working · 14 done today · $6.20 today
```

## Next

- [docs/agents/HANDOFF.md](docs/agents/HANDOFF.md): AI agents start here (current state, open work)
- [docs/index.md](docs/index.md): documentation map
- [docs/design.md](docs/design.md) and [docs/tech.md](docs/tech.md): product and tech overviews on one page each
- [docs/spec/index.md](docs/spec/index.md): the specification
- [docs/plans/README.md](docs/plans/README.md): plans and how they are written
- [CONTRIBUTING.md](CONTRIBUTING.md): gate, commits, pull requests

Go source wins when docs disagree with behavior, and the spec gets fixed. For features not built yet, the spec is the reference.

## License

MIT. See [LICENSE](LICENSE).
