# Recorded agent output

Real output of agent CLIs, kept so the parsers and error rules are tested
against what the CLIs print rather than a guess (errors.md §5). Session ids,
uuids, working directories and credential times are replaced with
placeholders (`<session-id>`, `<uuid>`, `<cwd>`, `<redacted>`) before a file
is saved. Nothing else is changed.

## claude 2.1.332 (2026-12-06)

One paid call, prompt "reply with ok" on stdin, run in an empty directory:

```sh
printf 'reply with ok' | claude -p --output-format stream-json --verbose \
  --tools Read,Grep,Glob --strict-mcp-config
```

Exit 0, empty stderr.

| File | What |
|---|---|
| `claude-2.1.332-stream-init.json` | the `system` `init` line, cut to the fields that matter: `tools` is exactly `Glob`, `Grep`, `Read` and `mcp_servers` is empty, so the claude entry is `ReadOnly` (plan E13). The `plugins`, `skills`, `agents` and `slash_commands` lists of the user's own setup are left out |
| `claude-2.1.332-stream-result-success.json` | the final `result` line. Its shape is the document `--output-format json` prints, so `ParseOutput` reads it |

Not recorded:

- The not-signed-in text. A run with a temp `HOME` and no
  `ANTHROPIC_API_KEY` was not made: the macOS Keychain may still hold the
  user's credentials, so it could not be shown to be free.
- Rate-limit, overload and usage-limit texts. They cannot be produced on
  demand; their fixtures in `../normalize/` are hand-written and named
  `synthetic-*.txt`.

The call's stream also showed the user's `SessionStart` hooks running
(`hook_started` and `hook_response` lines, not saved): `--tools` and
`--strict-mcp-config` do not stop hooks.
