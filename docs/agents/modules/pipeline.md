# pipeline

**Path:** `internal/pipeline`, with `internal/mermaid` (the diagram) and `internal/luaapi` (the spec file). Planned later: `pipeline/pipe`, `pipeline/edit` (quick fixes)  
**Status:** built for Mermaid pipelines (`CompileMermaid`, `CheckDiagram`, `Unconnected`) on `feat/mermaid-compile`  
**Depends on:** mermaid, expr, partproto, errs, core/budget, core/retry  
**Depended on by:** luaapi, engine, parthost, cli (`surface/cli/local`)

## Purpose

Checks a pipeline's `.mmd` diagram against its `.lua` spec and compiles the pair into an immutable execution graph. `internal/mermaid` parses and prints the diagram. `internal/luaapi` loads the spec file in the data-only sandbox. `internal/render` draws the graph.

## Owns

- The checks and their codes (`M2xxx`, `M3xxx`) that need both files: node and spec match, shapes and parts, port labels, orphans, cycles, upstream reads (`M3067`).
- Edges taken from the diagram as written. There is no edge inference.
- Compile at a fixed content hash.

## Invariants

- A run executes the pipeline version it started with.
- The diagram is the only source of structure. The spec file never adds nodes or edges.

## Spec

- [§7 Pipeline format](../../spec/07-pipeline-format.md#7-pipeline-file-format)
- [§7.4 The diagram](../../spec/07-pipeline-format.md#74-the-diagram)
- [§7.7 Validation](../../spec/07-pipeline-format.md#77-validation-mill-validate)
- Contract summary: [../interfaces/pipeline-format.md](../interfaces/pipeline-format.md)

When this module settles, rewrite this file from the source: entry points, public surface, internal structure, side effects, tests, gotchas.
