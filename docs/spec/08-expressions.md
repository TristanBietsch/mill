## 8. Expressions and templating

- `${{ … }}` in any string value of a spec file (§7.1) is a **CEL** expression. A string that's entirely one expression keeps its type (object, list, number). Otherwise the result is interpolated as text.
- Expressions are plain strings to Lua. The spec file is evaluated once, when the pipeline loads, and its Lua is never run per item; mill evaluates the CEL inside it at run time.
- Available variables:

| Variable | Meaning |
|---|---|
| `inputs` | Run inputs |
| `event` | The trigger payload |
| `item` | The current item's `data` (in `each` mode, or inside `with` for per-item evaluation) |
| `items` | All input items' `data` (in `batch` mode) |
| `nodes.<id>.item` / `nodes.<id>.items` | Output of an upstream node: one item, or all items. `<id>` must be upstream of the reading node in the diagram, through any kind of edge (`M3067`); a dotted edge `x -.-> node` adds the order without passing items (§7.4). For a part with named ports (`if`, `check`, `assert`) these are the items of every port in the order they were emitted; a skipped node has none. In `each` mode, `nodes.<id>.item` follows lineage (`meta.parents`) to *this* item's ancestor from that node when there is one; otherwise it's the node's first item. |
| `nodes.<id>.state`, `.exit_code`, `.files`, `.ws`, `.diff` | Node-run metadata |
| `run` | `id`, `number`, `started_at`, `pipeline`, `budget.remaining` |
| `loop` | Inside a `loop` part's body (1.x): `iter` (1-based), `max`, `prev` (the last try's output) |
| `env`, `secrets` | Environment and declared secrets. A secret is an opaque handle: it can be passed whole to a field the part marks as a secret, or to an `env` entry, but it can't be turned into a string or interpolated into a larger one (`"Bearer ${{ secrets.X }}"` is a validation error). Its value only reaches parts. |
| `now` | Current time |

- Helper functions on top of standard CEL: `json()`, `yaml()`, `text()`, `lines()`, `trim()`, `slug()`, `hash()`, `glob()`, `duration()`, `template()`, `default(a, b)`.
- **Lua over items** runs only inside the `lua` transform part (§10.1), sandboxed (no `os`, `io` or network) unless the pipeline is trusted and the node sets `unsafe = true`.


---

[← spec index](index.md)
