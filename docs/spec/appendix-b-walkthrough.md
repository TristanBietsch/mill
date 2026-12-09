## Appendix B. Walkthrough: from install to result

The whole loop: open mill, make a pipeline, have an agent use it, and get the result. Each step names the TUI keys or the command. The browser prototype follows the same keys.

### B.1 Install and load

1. Install: `brew install tristanbietsch/tap/mill` (both binaries), or `go install github.com/TristanBietsch/mill/cmd/mill@latest` and `…/cmd/milld@latest`.
2. Run `mill setup` once (§18.8). It finds your agents, picks a soundset, adds shell completion and the `≋` prompt, installs starter plugins (and `mill/rex` if rex is there), and starts the daemon.
3. Run `mill`. You hear "mill", and the board opens: failed, running and ready pipelines, one line each. `?` shows every key.

### B.2 Make a pipeline

A pipeline is two text files: a Mermaid diagram for its structure and a Lua spec file for its settings (§7). You write both in your own editor.

4. Run `mill new fix-flaky-test`. It writes `.mill/pipelines/fix-flaky-test.mmd` and `fix-flaky-test.lua` from a template.
5. Run `mill edit fix-flaky-test`. `$EDITOR` opens on the diagram, and mill draws it when you quit the editor. Draw the steps; `check` is a diamond because it branches:

    ```
    %% mill: 1
    flowchart LR
        ws[worktree]
        work[find and fix flaky tests]
        check{tests pass?}
        pr[draft PR]
        issue[open an issue]
        ws --> work --> check
        check -->|true| pr
        check -->|false| issue
    ```

6. Run `mill edit fix-flaky-test --spec` and say what each node does, keyed by its ID:

    ```lua
    return {
      pipeline = {
        description = "Find flaky tests, fix them and open a draft PR.",
        inputs  = { test = { type = "string", default = "" } },
        budget  = { max_tokens = 500000 },
        policy  = { allow_destructive = { "gh.pr", "gh.issue" } },
        outputs = { pr_url = "${{ nodes.pr.item.url }}", summary = "${{ nodes.work.item.summary }}" },
      },
      nodes = {
        ws    = { uses = "git.worktree", with = { repo = "." } },
        work  = {
          uses = "agent", model = "sonnet",
          with = { agent = { id = "claude" }, prompt = "@prompts/fix-flaky-test.md" },
          output = { summary = "string" },
        },
        check = { uses = "check", with = { sh = "make test" } },
        pr    = { uses = "gh.pr", with = { draft = true, title = "fix: flaky tests" } },
        issue = { uses = "handoff", with = { to = "gh.issue" } },
      },
    }
    ```

7. **Trigger:** add a nightly `cron` trigger to `pipeline.on` (§13), or leave `on` out if an agent should start it on demand.
8. Run `mill validate fix-flaky-test`. Each problem shows its file, line and column with a caret under the source, and `mill validate --fix` applies the safe fixes (§7.7).
9. Run `mill render fix-flaky-test` to see the diagram as box-drawing text, then `mill run fix-flaky-test --dry-run`. A dry run skips destructive steps, so nothing is pushed.
10. Commit both files. They are the whole pipeline, and the diff shows exactly what changed.
11. On the board the pipeline sits under READY with `never run`. After the dry run its text becomes `dry run ok · would open 1 draft PR`.

### B.3 Make an agent use it

There are two ways an agent works with a pipeline. Most setups use both.

**Inside the pipeline.** The `work` node *is* an agent: mill starts it unattended with the prompt from `@prompts/fix-flaky-test.md`, gives it a git worktree, and collects its result. Edit the prompt and the output schema in the `work` entry of `fix-flaky-test.lua`. If the agent asks a question mid-task, the node fails with `M6304` instead of waiting, and you tighten the prompt.

**From outside: an agent starting the pipeline.**

12. **Over MCP (recommended).** Register mill as a tool server for your agent, for example in Claude Code:

    ```sh
    claude mcp add mill -- mill mcp serve
    ```

    The agent now has `list_pipelines`, `describe_pipeline`, `run_pipeline`, `get_run`, `rerun` and `lint_pipeline`. Ask it, for example, *"run fix-flaky-test for TestCache_Expiry and tell me what changed"*. It calls `run_pipeline` with that input, then `get_run` until the run is done, and reads `outputs` (the PR link and a summary).

13. **From a shell.** Any agent that can run commands can call:

    ```sh
    mill run fix-flaky-test --input test=TestCache_Expiry --json
    ```

    It blocks until the run finishes and prints one JSON object with the state, cost and outputs. Progress goes to stderr, so the JSON stays clean. Exit codes say what happened (0 done, 1 failed, 9 over budget).

14. **From rex.** With `mill/rex` installed, a `rex.event` trigger can start the pipeline when a rex session is marked done, and a failing run can hand off to a new rex session with the error and logs.

### B.4 Watch it run

15. On the board, the pipeline moves to RUNNING and its text says which node is working. `enter` opens the run popup: one row per node with a timeline of where the time went and costs so far. `enter` on an agent node shows its screen (view-only).
16. `L` in the run popup shows the log. `/` searches, `za` opens folded agent output, and `f` follows new lines.
17. Nothing needs you during the run. Rate limits and flaky steps retry on their own (amber), and failures end the run with a clear error.

### B.5 Get the result

18. **Where results land:** the pipeline's real outputs, here a draft PR on GitHub and a Slack message, plus the run's `outputs` (`pr_url`, `summary`).
19. **In mill:** the pipeline returns to READY as `✓` with the result as its text (`draft PR #1301 · next 03:00`), and a new green square in its runs. `p` shows the preview line. `mill items fix-flaky-test#1/pr --json` prints exactly what a node produced.
20. **For the agent that started it:** `get_run` over MCP, or the JSON from `mill run --json`, both include the outputs.
21. **If it failed:** the error says what broke and what to type next, for example `help: mill rerun fix-flaky-test#3 --from check`. If you set a failure handoff, a GitHub issue or a rex session is already waiting with the context.
22. **From now on:** the nightly trigger runs it unattended. `mill status`, or the `≋✗1` prompt badge, tells you when something needs a look.

---

[← spec index](index.md)
