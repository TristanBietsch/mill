# M0 findings

Status: **draft, collecting.** What dogfooding the M0 prototype taught. Filled in as runs happen; finished after three nightly cron runs of `nightly-vuln-sweep-lite` ([M0 plan](M0-weekend-prototype.md) Task 11). Sections follow that task's Step 2.

## Run log

| # | Date | How | Result | Notes |
|---|------|-----|--------|-------|
| 0 | 2026-11-13 | by hand, `go run ./cmd/mill run examples/nightly-vuln-sweep-lite.mill.yaml --input notes=<tmp> --json` | done, exit 0, ~13s | scan 0 items (6.6s), triage 1 item (5.1s), write 1 item. Report: `No findings.` |
| 1 | | cron | | |
| 2 | | cron | | |
| 3 | | cron | | |

## File format

## Item model

## Edge inference

## `${{ }}` in shell strings

- **`--input` values read as JSON even for string inputs.** `--input test=true` gave a `type: string` input the boolean `true`, and `sh: ${{ inputs.test }}` then failed as "not a string". Fixed in M1 slice B: a string input keeps the typed text.

## What the vuln sweep needed that M0 lacked

- (Closed in M1 slice C: the example now has `when` on the agent step and a `no-findings` step.) **`when` to skip the agent on zero findings.** Run 0: `scan` emitted 0 items and `triage` still called `claude/haiku` (5.1s, one paid call) to write `No findings.`. With `when: ${{ size(nodes.scan.items) > 0 }}` the run would finish in the scan's time; the report step would then need a fallback line.

## Cron behaviour

## Verdict on D9 and D10
