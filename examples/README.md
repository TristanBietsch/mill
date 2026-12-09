# Examples

Pipelines you can run with `mill run` (in-process; `--local` says so explicitly and keeps that meaning once a daemon exists). Each is a pair: `<name>.mmd`, the Mermaid diagram, and `<name>.lua`, the spec of each node (spec §7). Check one without running it with `mill validate <file>`, draw it with `mill render <file>`. Each one is also run by `internal/surface/cli/testdata/script/examples.txtar`, so they stay working.

Build the binary first:

```sh
go install ./cmd/mill      # puts mill in $(go env GOPATH)/bin, usually ~/go/bin
```

## hello

Two `sh` steps and an output.

```sh
mill run examples/hello.mmd | jq -r .greeting     # hello, mill
mill run examples/hello.mmd --json | jq .outputs.greeting
```

## pipe-demo

Items in on stdin, through `jq`, filtered, out on stdout. mill behaves like any other filter.

```sh
printf '{"n":1}\n{"n":2}\n{"n":3}\n' | mill run examples/pipe-demo.mmd --stdin
# {"n":20}
# {"n":30}
```

## nightly-vuln-sweep-lite

Runs `govulncheck` on a Go repo, asks an agent to triage the findings, and writes a dated note.

```sh
mill run examples/nightly-vuln-sweep-lite.mmd
mill run examples/nightly-vuln-sweep-lite.mmd --input repo=~/code/app --input notes=~/notes/security
mill run examples/nightly-vuln-sweep-lite.mmd --input agent=claude/sonnet
```

| Input | Default | Meaning |
|---|---|---|
| `repo` | `~/Documents/personal/dev/rex` | Go module to scan |
| `agent` | `claude/haiku` | Agent and model that triages |
| `notes` | `~/notes` | Folder for `vuln-YYYY-MM-DD.md` |

It needs `go`, `jq` and a signed-in `claude` on PATH. `govulncheck` runs through `go run` at a pinned version, so nothing is installed globally.

### Run it every night from cron

```cron
30 3 * * * PATH=/opt/homebrew/bin:/usr/local/go/bin:/usr/bin:/bin $HOME/go/bin/mill run --local $HOME/Documents/personal/dev/mill/examples/nightly-vuln-sweep-lite.mmd >> $HOME/.local/state/mill/vuln-sweep.log 2>&1
```

Why the `PATH=` part: cron starts jobs with a minimal PATH (`/usr/bin:/bin`) that doesn't include Homebrew, where `claude` and `jq` usually live, or Go. Without it the run fails with `M6101 claude not found on PATH`. mill passes PATH, HOME and a few locale variables to each step and nothing else, so the PATH you set here is the PATH the steps see.

Create the log folder once: `mkdir -p ~/.local/state/mill`. Each run also keeps its full record under `~/.local/share/mill/runs/<run-id>/` (events, items, logs).

## retry-and-budget

A step that fails twice and is tried again, a step with a deadline, and a token limit for the whole run.

```sh
mill run examples/retry-and-budget.mmd
mill run examples/nightly-vuln-sweep-lite.mmd --budget-tokens 200k
```

- `retry:` says how often (`max`), how long to wait (`backoff`) and for which failures (`on`: `exit:7`, `class:rate_limited`, `code:M6201`). Each try is its own node-run with its own logs (`flaky@1`, `flaky@2`, …). Without `retry:`, mill retries twice, and only failures that are safe to repeat.
- `timeout:` is a step's deadline (default 30 minutes, 2 hours for an agent). A step past it is stopped and fails with `M4201`.
- `budget: {max_tokens: …}` or `--budget-tokens` ends a run that has used too many tokens: exit code 9, error `M4101`.

## retry-rate-limit

An agent that is rate limited once and answers on the next try, with no `retry:` key.

```sh
mill run examples/retry-rate-limit.mmd
```

- The echo agent fails the first call with `429 rate limit, retry after 1s`. mill reads that as `M6201`, class `rate_limited`, and because the agent is read-only the default policy tries again after at least 1s (`↻` on stderr).
- Only read-only agents are retried by default: echo, and claude, which mill runs with read-only tools.

## each-fanout

Runs one step once per item, two at a time, and keeps the results in input order.

```sh
mill run examples/each-fanout.mmd
mill run examples/each-fanout.mmd --input 'words=one two'
```

`mode: each` gives every item its own run of the step (its own logs under `logs/shout[0]@1…`), `concurrency` caps how many run at once, and `when` skips a step for the whole run. Steps that do not depend on each other always run at the same time.

## check-and-branch

Runs a test command and takes one of two branches by its exit code. It shows the parts that need no shell and no agent: `check`, `map`, `exec`, and `in: node.port`.

```sh
mill run examples/check-and-branch.mmd --input repo=~/code/app
mill run examples/check-and-branch.mmd --input repo=. --input 'test=make check'
```

`check` never fails the run because the command failed: it puts one item, `{passed, exit_code, output}`, on its `true` or `false` port. The node that reads the other port is skipped, and so is everything that only reads from it.

### Writing your own

Parts in this version: `sh`, `exec`, `check`, `agent`, `map`, `filter`, `if`, `assert`, `fail`, `noop`, `stdout`. `mill explain M3011` explains ports.

Every step that should receive another step's items needs `in: <step>` unless it references that step in an expression (`${{ nodes.scan.items }}`). A step that references no other step and has no `in:` is a *source*: only the first source in the file gets `--stdin` items, and the others start empty.

## morning-brief-lite

Fetches two feeds, asks an agent for a short summary, and appends it under a dated heading to `brief.md` in your notes folder.

```sh
mill run --local examples/morning-brief-lite.mmd
mill run --local examples/morning-brief-lite.mmd --input feed_a=https://example.com/feed.xml --input notes=~/notes/daily
```

| Input | Default | Meaning |
|---|---|---|
| `feed_a` | `https://go.dev/blog/feed.atom` | First feed URL |
| `feed_b` | `https://github.blog/feed/` | Second feed URL |
| `agent` | `claude/haiku` | Agent and model that summarizes |
| `notes` | `~/notes` | Folder for `brief.md` |

- Each feed is cut to its first 40 000 bytes, so the prompt stays bounded whatever a feed holds; `budget.max_tokens` is 100k, about twice what one run needs.
- Feed text never becomes shell syntax: the URLs reach `curl` as arguments (`exec`, no shell parses them), and the summary reaches the `append` step only on stdin.
- A feed that cannot be fetched fails the run (`M5201`) and leaves `brief.md` as it was.

It needs `curl` and a signed-in `claude` on PATH.

```cron
0 7 * * * PATH=/opt/homebrew/bin:/usr/bin:/bin $HOME/go/bin/mill run --local $HOME/Documents/personal/dev/mill/examples/morning-brief-lite.mmd >> $HOME/.local/state/mill/morning-brief.log 2>&1
```

## budget-stop

A run stopped by its token budget: the test agent reports more tokens than `budget.max_tokens: 10` allows, so the run stops with `M4101` and exit code 9.

```sh
mill run --local examples/budget-stop.mmd; echo "exit $?"     # exit 9
```

## cancel

The Ctrl-C test fixture: an agent whose child process sleeps (`secs`, default 317) and writes its pid to `pidfile` (default `/tmp/mill-cancel.pid`). Press Ctrl-C: the run ends `cancelled`, and the child is gone too.

```sh
mill run --local examples/cancel.mmd --input secs=30
```

`retry-rate-limit`, `budget-stop` and `cancel` use the echo test agent, so they cost nothing. Put it on PATH first: `go build -o ~/go/bin/mill-echo-agent ./internal/testutil/echoagent`.
