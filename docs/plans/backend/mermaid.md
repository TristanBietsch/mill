# Mermaid pipelines: the plan

Date: 2026-12-06. Status: answered by the owner on 2026-12-06 (§4); P1, the spec update, done on branch `docs/mermaid-spec` (uncommitted). Was `mermaid-proposal.md`. Source brief: `~/Documents/personal/dev/exec/briefs/mill-mermaid-owner-brief.md`.
Tree read: `~/Documents/personal/dev/mill-M1g` (M0 to slice F, slice F uncommitted). Brief path fixes applied: spec is `docs/spec/`, mockups are `mockups/v2/index.html`.

## 0. Summary

1. **Write our own parser and renderer.** No Go library covers the v1 subset with strict line:col errors, a canonical writer, an 80-column layered layout and live status colors. mermaid-ascii turns any line it cannot parse into a node and throws node shapes away. Borrow ideas (MIT) from mermaid-ascii, mmaid-go and go-mermaid; copy no code unless attributed.
2. **Size:** about 16 focused days for the whole brief, 12 of them for the DONE WHEN demo.
3. **Seven questions block the spec update** (§4): Lua versus E1, the headless 1.0 scope, the node-spec schema, where pipeline-level keys live, what an edge label means, cycles, and the M2 frozen-file layout. Six more can take the recommended default.

## 1. Library survey

Counts from `gh api`, 2026-12-07 UTC. Source read from shallow clones outside the repo (`/private/tmp/claude-502/mermaid-survey/`); nothing built or run. Claims marked † were re-checked by hand against the source.

| Library | License | Last release / commit | Stars, issues open/closed, PRs merged | Output | Layout | v1 subset | Strict errors with line:col | Canonical writer | 80 cols / pan | Live status color | Tests |
|---|---|---|---|---|---|---|---|---|---|---|---|
| [AlexanderGrooff/mermaid-ascii](https://github.com/AlexanderGrooff/mermaid-ascii) | MIT† | 1.6.2 (2026-11-17) / 2026-12-02† | 1633†, 21/12, 68 | terminal text | greedy grid, child one column past parent (`pkg/graph/graph.go:185-307`); A* edge routing (`arrow.go:48-91`); no layering, no crossing reduction | partial: rounded, diamond and stadium parsed then drawn as plain boxes (no shape field, `mapping_node.go:7-17`†) | no: an unparsed line becomes a node (`parse.go:679-686`†), stray `end` dropped (`:663-670`), one error with no position (`:525`) | no | `MaxWidth` only shrinks padding (`render/diagram.go:88-101`); no pan | `classDef` color baked into the string | 32 test files, 145 goldens, no graph fuzz |
| [aaronsb/mmaid-go](https://github.com/aaronsb/mmaid-go) | MIT (+ attribution lines) | v0.6.1 (2026-10-06) / 2026-10-05 | 11, 4/5, 34 | terminal text | layered on a grid: longest path, barycenter with crossing count, subgraph as compound vertex (`internal/layout/hierarchy.go:30-35,283,360`) | yes | no: `ParseFlowchart(text) *graph.Graph` returns no error (`internal/parser/flowchart.go:173`†) | no | no width option found | themes, needs re-render | 33 test files, goldens, no fuzz |
| [zkrebbekx/go-mermaid](https://github.com/zkrebbekx/go-mermaid) | MIT | v0.1.6 (2026-09-10) / 2026-11-07 | 13, 13/1, 28 | SVG | Sugiyama on floats (`internal/layout/acyclic.go`, `rank.go`, `position.go`) | yes | mostly: real lexer, `errAt(line, col)` (`internal/parser/parser.go:244-248`†); stray `end` dropped (`:47-52`) | no | n/a | n/a | 71 test files, fuzz |
| [julianshen/mmgo](https://github.com/julianshen/mmgo) | MIT | none / 2026-05-16 | 2, 0/10, 216 | SVG, PNG | Sugiyama, exported `pkg/layout` | yes | line only (`pkg/parser/flowchart/parser.go:35,42`) | not checked | n/a | n/a | 86 test files, no fuzz |
| [sammcj/mermaid-check](https://github.com/sammcj/mermaid-check) | Apache-2.0 | v0.5.1 (2026-08-31) / 2026-11-10 | 8, 0/6, 19 | none (linter) | none | AST only | no: skips bad lines (`parser/flowchart.go:256-259`), column hard-coded to 1 | no | n/a | n/a | 52 test files |
| [d2lang/dagro](https://github.com/d2lang/dagro) | MIT + NOTICE | v0.4.1 (2026-11-27) | 4, 0/0, 9 | layout only | Dagre 3.1.1 port, compound graphs, floats | n/a | n/a | n/a | n/a | n/a | golden + oracle tests |
| [gverger/go-graph-layout](https://github.com/gverger/go-graph-layout) | MIT | v0.3.0 (2025-03-24) / 2025-04-15 | 98, 4/1, 6 | layout only | partial Sugiyama, README says Brandes-Köpf "80% done"; pulls gonum | n/a | n/a | n/a | n/a | n/a | few |

Non-Go, reference only (the brief forbids non-Go runtimes): fasouto/termaid (Python), Pretty-mermaid-skills (JS), pi-mermaid (TS), nereid (Rust).

mermaid-ascii module notes: about 780 LOC parser, about 2,870 LOC layout and drawing; regexes compiled on every call inside a recursive `parseString` (`parse.go:416-525`); global logrus logger; `panic("Unknown direction")` (`direction.go:38`); gin, cobra and logrus in the library's `go.mod`; `Draw` returns a `string` and every field is unexported, so there is no AST or layout result to reuse.

The search stopped at a GitHub API rate limit, so small Go repos may be missing.

### Recommendation: write our own

Fork, vendor-and-adapt and write were weighed. Write wins:

1. **Fork mermaid-ascii: no.** We would replace the parser (silent fallback, no positions, no AST, no shapes) and the layout (no layering). What is left is A* routing and junction merging, about 600 LOC. Its dependencies (gin, cobra, logrus) break mill's depguard layering. A fork also means tracking an upstream we diverge from on day one.
2. **Vendor mmaid-go or go-mermaid: no.** Neither has strict errors or a writer, both keep their model under `internal/`, and go-mermaid's layout is float SVG. Adapting means rewriting their data model around ours.
3. **Write: yes.** The v1 grammar is small (header, three node shapes plus rect, subgraph, three edge forms, `%%`). A hand-written lexer and recursive-descent parser with `Pos{Line, Col}` on every token, an error for anything outside the subset (stray `end` included), and a deterministic printer is about 600-900 LOC. That suits golden files and a `FuzzParse` round-trip property (parse, print, parse, same AST; print is idempotent). The layered layout on integer cells is about 1,500-2,500 LOC: cycle removal, longest-path layers, barycenter ordering, cell coordinates, grid edge routing, and a canvas with a separate style layer, so a status change repaints colors without a new layout. No new runtime dependency: `golang.org/x/term` (already allowed, `internal/archtest/layers.txt:47`) for raw mode when panning.
4. **Borrow as reference (MIT; attribute anything copied):** mermaid-ascii grid A* (`arrow.go:48-91`), junction merging (`draw.go:491`), wide-rune label width (`draw.go:57-111`); mmaid-go compound-vertex subgraph layout (`internal/layout/hierarchy.go`); go-mermaid token and error style (`internal/lexer`, `internal/parser`); dagro's phase split.

## 2. Impact map

### 2.1 What has to change

There is no Lua anywhere in the code and no `gopher-lua` in `go.mod`. `internal/config/settings.go` reads only `MILL_*` variables. The YAML library is imported in one place, `internal/pipeline/parse.go:15`. The engine reads only the compiled `pipeline.Graph` (`internal/engine/actor.go:160-193`), so it survives as is if the new front end produces the same `Graph`.

| Area | file:line | What | Fate |
|---|---|---|---|
| Spec types | `internal/pipeline/spec.go:21-74` | `Spec`, `InputDecl`, `NodeSpec`, `OutputSpec`, `Pos` | migrate: built from `.mmd` + Lua |
| Graph | `internal/pipeline/spec.go:78-162` | compiled form the engine reads | keep; trim fields that lose their home |
| YAML parse | `internal/pipeline/parse.go:44-115`, key lists `:33-39`, YAML error map `:478` | top-level and node keys | delete (about 670 LOC) |
| Node ID rule | `internal/pipeline/parse.go:244` | `^[A-Za-z0-9][A-Za-z0-9_-]*$` | keep; Mermaid IDs must match it |
| Value checks | `internal/pipeline/parse.go:537-660` | duration, backoff, retry matchers, `max_tokens` | move to the node-spec loader |
| Compile | `internal/pipeline/compile.go:39-264` | part lookup, `with`, `when`, `in`, `needs`, ports | migrate: edges come from `.mmd` |
| Input inference | `internal/pipeline/compile.go:214-248` | primary-upstream inference, `M3021` | delete; edges are explicit |
| Expr positions | `internal/pipeline/compile.go:376-539` | `strPos`, `locateExpr`, `refOffset` (YAML-scalar specific) | rewrite for Lua source positions |
| Cycle check, topo order | `internal/pipeline/compile.go:189-196`, `:576-638` | rejects every cycle with `M3020` | keep (see Q6) |
| Bundle hash | `internal/pipeline/compile.go:640-641` | hashes one file | migrate: hash `.mmd` + spec |
| Unread ports | `internal/pipeline/unconnected.go:24` | `M3030` | keep; becomes the "unlabeled branch edge" check |
| Expressions | `internal/expr/env.go:29-35`, `scan.go:32`, `template.go:58` | CEL `${{ }}` | keep if CEL stays (Q3) |
| Local run | `internal/surface/cli/local/local.go:59-130` | reads one file, `Parse`, `Compile`, `checkInputs` (`:133`) | migrate: two files |
| Lint | `internal/surface/cli/local/lint.go:12`, `internal/surface/cli/lint.go:28-95` | compile + `Unconnected`, `--json`, `--strict` | keep, new input |
| CLI usage | `internal/surface/cli/main.go:19`, `run.go:26`, `lint.go:12` | `<pipeline.mill.yaml>` | migrate |
| CLI flags | `internal/surface/cli/run.go:73` `--stdin`, `:81` `--input` | items and inputs | keep; `--input` depends on Q4 |
| Engine gates | `internal/engine/actor.go:294,371` (`when`), `:414,434,703` (`each`), `:875` (outputs), `engine.go:202` (inputs) | | keep if Q3/Q4 keep the keys |
| Error codes | `internal/errs/codes.go:18-45` | `M2101` "YAML parse error" (`:32`), `M3021` "ambiguous input" (`:41`) | retire `M2101` and `M3021` (codes are never reused); new codes listed in §2.4 |
| Error pages, goldens | 13 explain pages, 26 goldens, `internal/errs/testdata/caret.txt`, `samples_test.go` | YAML examples | rewrite, regenerate |
| Archtest | `internal/archtest/layers.txt:19` (pipeline is L2), `:33` (`luaapi` L5), `:49` (yaml in ext 2), `:52` (gopher-lua in ext 5) | | Lua evaluated in L5, result passed to L2 as plain data; drop yaml |
| Coverage floors | `internal/archtest/coverage.txt:15` (expr 90%), `:26` (pipeline 92%) | | new package `internal/mermaid` gets a floor |
| Examples | `examples/*.mill.yaml` (10 files, 344 lines), `examples/README.md` (19 refs) | | migrate to `.mmd` + `.lua` |
| Testscripts | 14 `.txtar`, 780 lines, 28 embedded pipelines; `examples.txtar` runs every example | | rewrite |
| Go test fixtures | `internal/pipeline/pipeline_test.go` (62 YAML builds), `internal/engine/engine_test.go:107` `compile()` helper (45 builds across engine tests), CLI tests (8) | | rewrite through one helper |
| Spec | `docs/spec/02-principles.md:22` ("YAML for pipelines"), `07-pipeline-format.md` (whole chapter; §7.6 layout sidecar `:190`), `08-expressions.md:1-25`, `10-builtin-parts.md:26-53`, `14-piping.md:42` (`--save` writes YAML), `17-cli.md:15-17,184,195-210`, `18-tui.md:226-231` ("the buffer is YAML"), `19-config-lua.md:3,181` (§19.7 Lua pipelines export to YAML), `26-examples.md`, `29-errors.md:104` | | rewrite 07, 19.7, 17.8, 18.7; edit the rest |
| ADRs | `docs/agents/DECISIONS.md:35` (ADR-004), `:75` (ADR-009) "Pipelines are `*.mill.yaml`" | | supersede with a new ADR |
| Other docs | `docs/pipeline-format.md` (13-line stub), `docs/agents/interfaces/pipeline-format.md`, `docs/agents/modules/pipeline.md`, about 25 files mentioning `.mill.yaml`, `mockups/v2/index.html:2292,2760,3158` | | rewrite or edit |

### 2.2 Key-by-key mapping

Classes: **D** = diagram structure, **S** = the owner's node-spec list (inputs and outputs, tool or plugin, model, retries, timeout, failure route), **none** = no home in the owner's model.

| YAML key | Parsed at | Class | Proposed home |
|---|---|---|---|
| `nodes.<id>` | `parse.go:88,246` | D | diagram node ID |
| `in: a`, `in: [a, b]` | `parse.go:271`, `compile.go:108` | D | `a --> n`; several incoming edges, ordered by first appearance in the file |
| `in: x.port` | `compile.go:109-129` | D | `x -->\|port\| n` (Q5) |
| `needs` | `parse.go:273`, `compile.go:143` | D if defined | `-.->` = order only, no items (Q5) |
| `uses` | `parse.go:264` | S | tool or plugin |
| `with` (`run`, `argv`, `prompt`, `dir`, `expr`, `cond`, `that`, `else`, `agent`) | `parse.go:269,315` | none, except `agent` ≈ model | the tool's arguments (Q3) |
| `retry.max` | `parse.go:297` | S | retries |
| `retry.backoff`, `retry.on` | `parse.go:551-625` | beyond S | part of "retries" (Q3) |
| `timeout` | `parse.go:299` | S | timeout |
| `on_error: fail\|continue` | `parse.go:292` | S | failure route; `route` to an `error` port is after 1.0 (`07-pipeline-format.md:46`) |
| `mode: each`, `concurrency` | `parse.go:275,279` | none | node spec (Q3) |
| `when` | `parse.go:289` | none | node spec, or rewrite as a diamond (Q3) |
| `io` | `parse.go:267` | none | node spec (Q3) |
| `${{ }}` expressions | `compile.go:378` | none | CEL strings inside Lua (Q3); a `nodes.x` reference with no edge in the diagram is an error |
| `name`, `description`, `mill: 1` | `parse.go:66-80` | none | name from the file name; `description` in the `pipeline` table; version is the first line `%% mill: 1` (Q4) |
| `inputs` | `parse.go:84,180-219` | none | pipeline table in the spec file (Q4) |
| `outputs` | `parse.go:93,357` | none | pipeline table (Q4) |
| `budget.max_tokens` | `parse.go:97,628` | none | pipeline table (Q4) |
| stadium start/end | no code | new | terminals, no spec (Q9) |
| subgraph | no code; `pipeline` part not built | new | Q8 |

### 2.3 Examples

| Example | Expressible in v1 + node spec? | Needs from §4 |
|---|---|---|
| `hello` | yes: `who --> greet` | Q3 (`with`), Q4 (outputs) |
| `pipe-demo` | yes: `scale --> keep-big --> print` | Q3 (`io`) |
| `retry-rate-limit` | yes, one node | Q4 (outputs) |
| `retry-and-budget` | yes: `flaky --> quick` | Q3 (`retry.backoff`, `retry.on`), Q4 (budget, inputs) |
| `check-and-branch` | yes: `test{test} -->\|true\| passed`, `-->\|false\| failed`, both `--> say` | Q5 (label = port), Q3 (CEL in `map`), Q4 |
| `morning-brief-lite` | yes: `fetch --> summarize --> append` | Q3, Q4 (4 inputs, budget) |
| `cancel` | yes, one node | Q4 (inputs) |
| `budget-stop` | one node; the point is the budget | Q4 |
| `nightly-vuln-sweep-lite` | only rewritten: two `when` gates become a diamond with `found` / `none` edges; one gate reads `nodes.scan.items` with no data edge | Q3, Q5 |
| `each-fanout` | structure only; the point is `mode: each` + `when` | Q3 |

Every example survives if Q3 and Q4 take option (a). With the owner's list as written, only `hello`, `pipe-demo` and `retry-rate-limit` survive, and even they need `with`.

### 2.4 Migrate, delete, add

- **Delete:** `internal/pipeline/parse.go` YAML half (about 670 LOC), input inference (`compile.go:214-248`), YAML position helpers (`compile.go:376-539`), `go.yaml.in/yaml/v4` from `go.mod` and `layers.txt:49`, the 10 `.mill.yaml` examples, `docs/spec/19-config-lua.md` §19.7, §7.6 layout sidecar, §18.7 YAML editor (if Q12 default).
- **Migrate:** compile (about 40% kept: part checks, ports, cycle, topo), 14 testscripts, about 115 Go test fixtures (through one `testpipeline` helper so later changes touch one place), 13 explain pages and goldens, lint and local run, docs.
- **Retire codes:** `M2101` (YAML parse error), `M3021` (ambiguous input).
- **New codes** (each needs a line in `codes.go`, a sample, a page and goldens in one commit): Mermaid syntax error (unsupported or malformed, with line and column); node has no spec; spec has no node; unreachable or orphan node (spec reserves `M3024`); branch edge has no label; human-input part (spec reserves `M3206`, `docs/spec/29-errors.md:104`); Lua spec error.
- **Add:** `internal/mermaid` (L2: lexer, parser, AST, printer, fuzz), `internal/render` (L2 or L7: layout, canvas, viewport), node-spec loader in `internal/luaapi` (L5, gopher-lua data-only sandbox), `gopher-lua` in `go.mod` (pure Go).

## 3. Conflicts found

Evidence for the questions in §4. Every quote re-checked.

1. **Lua was cut today.** `docs/plans/backend/M1-engine-core.md:611` (E1): Lua config "**Cut to 1.x** by the 1.0 rule … None of the three dogfood pipelines reads config … The settings registry is where Lua plugs in later", answered "user, 2026-12-06: accepted". `:593` lists what went: `init.lua`, `settings.lua`, `.mill/mill.lua`, `mill.setup`, `mill.agent`, gopher-lua, `M8001`, `M8004`. The brief says Lua stays for config and node specs, and "ask me before changing Lua's role".
2. **1.0 is headless.** `docs/plans/headless-1.0.md:8` (D1): "No TUI, no gateway, no plugins." `:33` cuts the whole TUI and editor; `:53` cuts `mill new` and `render` from M5-lite; `:37` cuts import/export bundles to M9. The brief's DONE WHEN needs `render` and live status in the diagram. `:49` still says "Kept on purpose: Lua config", stale since E1.
3. **YAML is a principle and two ADRs.** `docs/spec/02-principles.md:22`: "JSONL on the wire, YAML for pipelines, Lua for config"; `docs/agents/DECISIONS.md:35,75`; `docs/spec/19-config-lua.md:3`: "Pipelines stay in YAML (§7) because the canvas has to read and write them losslessly." The brief overrides these; the spec update supersedes them (no question needed).
4. **The engine runs DAGs only.** `internal/pipeline/compile.go:189-196` rejects any cycle (`M3020` "cycle outside a loop"). Loops are the `loop` part (ADR-032), cut to 1.x; only `agent.loop` comes in M3. The brief rejects only "cycles with no exit condition", which implies some cycles run.
5. **Subgraph is not a sub-pipeline today.** The `pipeline` part (`docs/spec/10-builtin-parts.md:35`) runs another pipeline by name as a child run; it is not built, and sub-pipelines are out of slice C (`M1-engine-core.md:320`). A Mermaid subgraph is inline, with no file, name, inputs or outputs.
6. **M2 assumes one YAML file per pipeline.** `~/Documents/personal/dev/mill-M2plan/docs/plans/backend/M2-daemon.md:161` freezes `pipeline/<name>.mill.yaml`; recovery (`:286-288`) and rerun (N11, `:111`) compile the frozen copy; C1, C4 (`:70,73`) rest on "M1 E1 cut Lua altogether" and "There are no config files"; C3 (`:72`) moves fsnotify reload to M4. Two source files change the hash, the frozen layout and the naming rule.
7. **CLI names collide.** `mill lint` is specified and built (`docs/spec/17-cli.md:17`, slice F, F4); the brief says `validate`. `import`/`export` mean bundles, gists and n8n (`17-cli.md:59-60,70`). `mill new` is the LLM wizard (`17-cli.md:9-13`). `render --format mermaid` (`:184`) duplicates `fmt`.
8. **Stdin is items.** `docs/spec/14-piping.md:17`: "`--stdin` (or `-` as the input) reads items from stdin"; `:19`: progress goes to stderr so pipes stay clean. `cat p.mmd | mill run` is ambiguous, a piped `validate` cannot find the spec file, and a live diagram cannot go to stdout.
9. **Glyphs differ from rex.** mill: `⊘` disabled, `◌` not trusted, `↯` crashed (`docs/spec/04-concepts.md:59-67`). rex: `⊘` crashed, `◌` queued (`~/Documents/personal/dev/rex/docs/themes.md:179`). mill rule 8 (`docs/spec/18-tui.md:18`): "Red failed · amber retrying … · blue running · green ok · grey everything else."

rex state colors (`~/Documents/personal/dev/rex/internal/catalog/theme/builtin.go:36-39`): working and queued `#6EA8FE` (ansi 4), done `#4E9E6E` (ansi 10), failed `#F26B6B` (ansi 1), crashed `#8B91A1`, warn `#F5B94A` (ansi 3). Glyph before color (`themes.md:38`): meaning must survive with no color. Color only on a terminal with `NO_COLOR` unset, `TERM` not `dumb`, no `--no-color`; `CLICOLOR_FORCE=1` forces it (`rex/docs/cli.md:85`). rex's READY state has no mill counterpart, since mill never waits on a person.

## 4. Questions for the owner

### 4.0 Answers (owner, 2026-12-06)

| Q | Answer | What it means |
|---|---|---|
| Q1 Lua | **(c)** | Node specs in Lua now, evaluated in a data-only sandbox. Config in Lua comes back at M2, with `milld` reloading it. E1 stays for M1: no `init.lua` in `--local` |
| Q2 1.0 scope | **(a)** | New decision D6 in [headless-1.0.md](../headless-1.0.md): the Mermaid format, validator, `render` and live run status are in 1.0, after M1 merges and before M2 is coded. The full-screen TUI stays in 1.x |
| Q3 node spec | **(a)** | Node spec = today's node keys minus `in` and `needs`. Expressions stay CEL strings `${{ }}` inside Lua values |
| Q4 pipeline keys | **(a)** | `<name>.lua` returns `{ pipeline = {...}, nodes = {...} }`; the name comes from the file name; version is the first line `%% mill: 1` |
| Q5 edge labels | **(a)** | Label = port of the source node; every edge out of a diamond is labeled; `-.->` = order only |
| Q6 cycles | **(a)** | Every cycle in the diagram is an error; looping lives inside a node (`agent.loop`) |
| Q7 frozen layout | **(a)** | Freeze `<name>.mmd` + `<name>.lua`; bundle hash covers both. M2's plan is edited by its own worker, not here |
| Q8–Q13 | **(a)** each | Subgraphs parse, validate and render, `run` refuses them until the `pipeline` part; stadium nodes are terminals with no spec; `validate` with `lint` as an alias, `new` writes a template, `import`/`export` copy the pair; stdin rules as Q11 (a); §18.7 editor, wizard drafting and the layout sidecar dropped; rex colors with mill glyphs |
| Syntax edges | defaults | `graph TB` = `TD`; chains `a --> b --> c` allowed; `a --> b & c`, `-- text -->`, `RL` and `BT` are parse errors |

The questions as asked, kept for the record. Recommended option first.

**Q1. Lua: E1 cut it today; the brief keeps it for config and node specs. What comes back?**
- (a) **Node specs only, as a data-only Lua file that returns a table; config stays `MILL_*` until 1.x.** Smallest change that meets the brief; E1's reason (no dogfood pipeline reads config) still holds. gopher-lua, sandbox (`docs/spec/19-config-lua.md:134`), about 1.5 days.
- (b) Reverse E1 fully: `init.lua` config plus node specs. About 2.5 days; brings back `M8001`/`M8004`.
- (c) Node specs in Lua now, config in Lua at M2 with `milld` reload (E1's own alternative).

**Q2. 1.0 is headless (D1): no TUI, `render` and `new` cut. Where does this brief go?**
- (a) **New decision D6: the format change, validator, `render` and live run status go into 1.0, after M1 merges and before M2 is coded.** The format blocks M2's frozen-file design (Q7); about 16 days added to the 44-day plan. The full-screen TUI board stays in 1.x.
- (b) Format and validator in 1.0 (about 8 days); renderer and live status in 1.x. Fails DONE WHEN until 1.x.
- (c) Whole brief in 1.x; 1.0 ships on YAML. Contradicts ".mmd is the only way", then a breaking migration after 1.0.

**Q3. The node-spec list (inputs and outputs, tool or plugin, model, retries, timeout, failure route) has no slot for `with`, `mode: each`, `concurrency`, `when`, `io`, `retry.backoff`/`retry.on`, or expressions. Without `with` no node can do anything.**
- (a) **Node spec = today's node keys minus `in`/`needs`: `uses` + `with` (the tool's arguments), `model`, `retry` (with backoff and `on`), `timeout`, `on_error`, `each`, `concurrency`, `when`, `io`. Expressions stay CEL strings `${{ }}` inside Lua values; Lua is data, never code that runs per item.** Keeps the engine and `internal/expr` as built; every example survives; the sandbox stays data-only.
- (b) Same keys, but Lua functions replace CEL. Deletes `internal/expr` (973 LOC with tests) and adds a per-item Lua VM to the engine; a bigger change to Lua's role.
- (c) Exactly the owner's list. `each`, `when` and budgets go; `each-fanout`, `budget-stop` and part of `nightly-vuln-sweep-lite` are lost.

**Q4. Pipeline-level keys (`inputs`, `outputs`, `budget`, `name`, `description`, format version, later `on` triggers, `env`, `secrets`) have no home in a `.mmd`.**
- (a) **The spec file `<name>.lua` returns `{ pipeline = { inputs, outputs, budget, ... }, nodes = { ... } }`. Name comes from the file name; version is a first-line comment `%% mill: 1`.** One sidecar per diagram, one place to look.
- (b) Pipeline keys in global config keyed by pipeline name. Two places to edit for one pipeline.
- (c) Mermaid front matter (`---` YAML block). Outside the v1 subset, and brings YAML back.

**Q5. What does an edge label mean, and what is `-.->`?** `check`, `if` and `assert` emit on named ports (`true`/`false`, `out`/`else`).
- (a) **Label = port name of the source node (`test -->|false| failed`); a diamond's outgoing edges must all be labeled with its ports; `-.->` = order only (`needs`), no items flow.** Maps one to one onto the built engine; `M3030` already checks unread ports.
- (b) Label = a CEL condition on the edge; a diamond compiles to a switch. Needs a new edge-condition feature; `check` and `assert` still need ports.
- (c) Both: a label that names a port is a port, anything else is a CEL condition. Ambiguous when a port and a condition look alike.

**Q6. Cycles: the engine runs DAGs only; the brief rejects only cycles with no exit condition.**
- (a) **v1 rejects every cycle in the diagram; looping lives inside a node (`agent.loop`, M3).** No engine change; event log, replay and node-run IDs untouched.
- (b) A subgraph with a labeled back edge compiles to the `loop` part. Pulls the generic loop (M8) into 1.0, about 4 days.
- (c) General cycles in the engine with an exit condition per back edge. Largest; touches scheduling, replay and node-run IDs.

**Q7. M2 freezes one YAML file per run. Decide the frozen layout before M2's plan review.**
- (a) **Freeze `pipeline/<name>.mmd` + `pipeline/<name>.lua`; bundle hash covers both; run numbers stay per pipeline name, the name from the file name.** Recovery and rerun read exactly what ran.
- (b) Freeze the compiled graph as JSON. Recovery stops depending on the parser version, but the frozen copy is no longer the user's file.
- (c) Build M2 on YAML and migrate later. Reworks recovery and rerun tests twice.

**Q8. Subgraph = sub-pipeline, but there is no sub-pipeline in the engine.**
- (a) **Parse, validate and render subgraphs now; `run` refuses a subgraph with a coded error until the `pipeline` part ships.** Keeps the meaning the brief gives it without building child runs now.
- (b) Flatten subgraphs into the parent at compile time (a visual group). Cheap, but not a sub-pipeline.
- (c) Build the `pipeline` part in 1.0: child runs, shared budget, recursion limit. About 4 days.

**Q9. Stadium = start/end, but "every node has a spec" and sources are nodes with no input today.**
- (a) **Stadium nodes are terminals: no spec, no tool; at most one start per graph, end nodes collect pipeline outputs.** Validation: a stadium with a spec is an error.
- (b) Stadium nodes need a spec like any node (e.g. `uses = "noop"`). Boilerplate in every spec file.
- (c) Start/end are optional decoration, ignored by the engine. Weakens "single source of truth".

**Q10. CLI names: `lint` is built, the brief says `validate`; `new`, `import`, `export` mean other things in spec §17.**
- (a) **`validate` is the command, `lint` stays as an alias; `new` writes a template `.mmd` + `.lua` (no LLM wizard); `import`/`export` copy a `.mmd` + `.lua` pair (bundles, gists, n8n stay in M9).** Built code and exit codes kept.
- (b) Rename `lint` to `validate`, no alias.
- (c) Keep both names as separate commands.

**Q11. Stdin already means items; a live diagram cannot go to stdout.**
- (a) **`render`, `validate` and `fmt` read the pipeline from stdin when given `-` or no file and stdin is a pipe; a piped `validate` checks structure only unless `--spec <file>`; `run` reads the pipeline only from a file; the live diagram goes to stderr, only on a TTY.** Keeps `mill run | jq` clean.
- (b) `--spec` required for every piped command.
- (c) `mill run` gets a `--pipeline -` flag and reads items from a file instead.

**Q12. "No GUI builder" removes the spec's TUI editor (§18.7), wizard drafting and the §7.6 layout sidecar.**
- (a) **Drop them; `$EDITOR` plus `fmt` is the editor.** Follows the brief as written.
- (b) Keep a 1.x TUI editor that writes `.mmd` through the canonical writer.
- (c) Decide at D5 after 1.0.

**Q13. "Follow rex's color rules": node states versus rex states.**
- (a) **Map mill node states to rex tokens and colors (running = working blue, pending = queued blue, ok = done green, failed = red, skipped/cancelled = grey, retrying = warn amber); keep mill's own glyphs and write the difference next to rule 8; `NO_COLOR`, `--no-color`, `CLICOLOR_FORCE` and glyph-before-color as rex does.**
- (b) Adopt rex's glyphs too and re-glyph mill's spec (`⊘`, `◌` change meaning).
- (c) Keep mill rule 8 colors and ignore rex.

**Also asked by the brief's "ask me before" rule:** v1 syntax edges. Default: accept `graph TB` as `TD` (Mermaid treats them as one), accept chains `a --> b --> c`, and make `a --> b & c`, `-- text -->` and `RL`/`BT` parse errors. Say if chains should be an error too.

## 5. Phased plan

These phases are milestone **MM** in [headless-1.0.md](../headless-1.0.md) (D6): after M1 merges, before M2 is coded. Each phase ends with `make check` green, an independent review and small signed commits. Sizes in focused days.

| # | Phase | Commits | Size | Needs |
|---|---|---|---|---|
| P0 | Owner answers Q1-Q13 (§4.0) | none | 0 | done 2026-12-06 |
| P1 | Spec update: ADR-057 superseding ADR-004/009, principle 16, chapters 07 (rewrite: `.mmd` + spec file, mapping table), 08, 10 (diamond, subgraph), 14, 17 (`validate`, `render`, `fmt`, `new`, `edit`, `import`, `export`), 18 (status colors, drop §18.7), 19 (node specs, drop §19.7), 26, 28, 29 (codes); headless-1.0 D6; M1 plan E1 note. M2 plan (Q1 (c) config in Lua at M2, Q7 frozen layout): owned by the M2 worker | `docs(spec): ...` one per chapter group | 1 | done 2026-12-06, uncommitted |
| P2 | `internal/mermaid`: lexer, parser, typed AST, canonical printer; goldens for every v1 form and every error with line:col; `FuzzParse` round-trip | `feat(mermaid): lexer and parser`, `feat(mermaid): canonical printer`, `test(mermaid): fuzz round-trip` | 2 | P1 |
| P3 | Node-spec loader: gopher-lua data-only sandbox in `internal/luaapi` (L5) returning plain structs; value checks moved from `parse.go:537-660` | `feat(luaapi): data-only node specs` | 1.5 | P1 |
| P4 | Compile `.mmd` + spec into today's `pipeline.Graph`; validator (unknown IDs, node without spec, spec without node, orphan and unreachable, cycles, unlabeled branch edges, human-input parts); new codes with pages and goldens | `feat(pipeline): compile from mermaid`, `feat(errs): mermaid and spec codes` | 2 | P2, P3 |
| P5 | Migrate: one `testpipeline` helper, 115 Go fixtures, 14 testscripts, 10 examples to `.mmd` + `.lua`; then delete the YAML parser, `M2101`/`M3021` retired, yaml dep removed | `refactor(test): ...`, `feat(examples): ...`, `refactor(pipeline)!: remove YAML` | 2 | P4 |
| P6 | Renderer: layers, ordering, cell coordinates, edge routing, shapes, subgraph boxes; fits 80 columns (label wrap, compact spacing), viewport with pan on a TTY, whole canvas plus a stderr note when piped; goldens at 80 and 120 columns | `feat(render): layered layout`, `feat(render): canvas and viewport` | 4 | P2 |
| P7 | CLI: `render`, `validate` (+ `lint` alias), `fmt`, `new`, `edit` (`$EDITOR`, re-render on save by polling mtime, no new dep), `import`, `export`; pipes per Q11 | `feat(cli): ...` one per command group | 1.5 | P4, P6 |
| P8 | Live status: `mill run` on a TTY redraws the diagram on stderr from engine events, status repaint without re-layout, rex colors and glyphs, `NO_COLOR` | `feat(cli): live run diagram` | 1.5 | P6, P7 |
| P9 | Docs: `docs/pipeline-format.md`, quickstart, agent docs, CHANGELOG, HANDOFF | `docs: ...` | 0.5 | all |

Total about 16 days. P2-P3 and P6 can run in parallel after P1. Spec as written: [§7](../../spec/07-pipeline-format.md) holds the format, the mapping and the checks (new codes `M2110`, `M2111`, `M2120`, `M2130`, `M3060`–`M3065`, `M3067`); ADR-057 records the decision.

**DONE WHEN demo needs** P1, P2, P3, P4, P6, P8 and the `render` and `validate` commands from P7: about 12 days. `fmt` comes almost free with the P2 printer. `edit`, `new`, `import` and `export` are not on the demo path. P5 is not either, but the brief's ".mmd is the only way" is not true until P5 lands, so it should ship in the same release.

Demo script: write `examples/demo.mmd` (`flowchart TD`, a stadium start, a diamond with `true`/`false` edges, a subgraph if Q8 allows) plus `examples/demo.lua`; `mill validate examples/demo.mmd` exits 0; `COLUMNS=80 mill render examples/demo.mmd` fits; `cat examples/demo.mmd | mill render` gives the same output; `mill run examples/demo.mmd` shows nodes turning from queued to running to done or failed in the diagram on stderr while JSONL items go to stdout.

## 6. Not checked

- Whether mmgo or mmaid-go ship a serializer (quick grep only); small Go repos past the API rate limit.
- Parts' own tests and `internal/partproto/conformance` for YAML (grep found none); spec chapter 06.
- What rex's `ansi` theme uses for `crashed` (unset there).
- Day sizes are estimates from the LOC above, not measured.
