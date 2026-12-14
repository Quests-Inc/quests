# ADR-0005. Node cards: the definition declares which parameters are shown on it

- Status: **proposed** (agreed with the owner on 2026-12-14, quest=666; this text fixes it before any code)
- Date: 2026-12-14
- Related: quest=666 (script editor readability), ADR-0003 (script graphs: the catalog, the ports endpoint, custom fields),
  `docs/scripts.md`

## Context

The editor draws a node as a coloured head with its ports. What the node *does* with its parameters — the constant's value,
the Compare's condition, the Code node's language, a custom node's fields — is visible only one node at a time, in the
inspector; a graph is readable only by clicking through it. The owner reads a wired graph "задним числом" and wants the few
parameters that matter on the card itself.

Two things already exist and carry the weight:

- `POST /api/script-nodes/ports` resolves a node's ports from its `(type, params)`; the editor caches the answer per that
  key, so a card could ride the same lookup without a new endpoint.
- Custom node definitions already carry *fields* — the parameters their author chose to make editable — but nothing says which
  of them deserve a glance.

## Decision

1. **The node definition declares which of its parameters are shown on its card** (the strip between the head and the ports).
   The node says — not the instance, not the editor. No per-instance marking, no editor-side format guessing.
2. **Built-ins:** a catalog entry gets a `Card func(params json.RawMessage) []CardRow` next to its `Ports`. `CardRow{Label,
   Value}` are short display strings the server formats from the parameters it already parses. Labels and formatting live with
   the node's own code — one source of truth, and a node added later (CI pipeline nodes, quest=665) declares its card in the
   same place it declares its ports.
3. **Transport:** the rows ride the existing ports response —
   `{"inputs": …, "outputs": …, "card": [{"label": …, "value": …}]}`. No new endpoint; the editor's per-`(type, params)`
   cache holds them; a missing `card` (an older server) simply means no rows. The rows are display-only: runs never read them.
4. **Custom nodes:** a field gets a `card` flag. The author marks it when writing a code node or baking a node; the server
   builds the row from the field — `label` plus the instance's value, else the baked default — in the same response. The
   editor therefore renders built-ins and custom nodes by one path: `portsOf(id).card`.

### What each built-in shows

| Node | Label → value |
|---|---|
| constant | значение → `"текст"` / `42` / `true` (by type) |
| convert | типы → `str → int` |
| code | язык → `sh` |
| parse | схема → `progress: int, …` (its fields) |
| compare | условие → `int ≥ 5` |
| any_of | тип → `int` |
| args | аргументы → `expr, …` |
| expr | формула → the expression |
| random | бросок → `int 1–6 · сумма` |
| regex | шаблон → `match · .*` |
| http.get / http.runner | адрес → `api.example.org` |
| json.get | путь → `value (str)` |
| json.build / text.build | входы → their names |
| markdown.table | столбец → `example[0]` |
| notes.by_row | таблица → `example · ok` |
| sink.value | переменная → `name: str` |
| sink.step_result | итог → `выполнен` / `ждёт` / `остановлен` / `провален` |
| sink.template_error | вид → `ошибка` / `таймаут` / `битый JSON` / `период закрыт` |
| sink.http | адрес → `POST https://…` |
| sink.socket | путь → `/path` |
| source.* | номер → the bound entity's id, only when set |

The rest (sink.done, sink.values, the plain sinks, source.signal, source.workspace) show nothing: their meaning is fully in
their title or their wiring.

## Consequences

- The ports endpoint's response grows an optional field; old editors ignore it, old servers send none. The graph format itself
  is untouched — a card row is computed, not stored.
- The editor's node box grows a strip; its height math and wire anchors account for it (a folded node shows the head only, as
  before).
- Custom nodes saved before the flag show no rows until their author marks fields; the flag is one boolean in the definition,
  so an old server also accepts a new definition with it (unknown JSON fields are ignored).
- `docs/scripts.md` documents the response field and the flag.
