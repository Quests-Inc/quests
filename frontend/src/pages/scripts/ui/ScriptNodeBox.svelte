<script lang="ts">
  import { CARD_PAD_Y, CARD_ROW_H, HEAD_H, ROW_H, portColor, type NodePorts, type ScriptNodeView } from '@/entities/script'
  import type { CardRow, End } from '@/shared/api/scriptgraph.gen.ts'

  /** One node: a coloured head with its title, editable widget rows, inputs and outputs. */
  let {
    n,
    ports,
    nodeParams,
    selected,
    picked,
    problems,
    pendingFrom,
    onDown,
    onPort,
    onFold,
    onCardChange,
  }: {
    n: ScriptNodeView
    ports: NodePorts | undefined
    nodeParams?: unknown
    selected: boolean
    picked: boolean
    problems: string[]
    pendingFrom: End | null
    onDown: (e: PointerEvent) => void
    onPort: (side: 'in' | 'out', n: ScriptNodeView, port: string, e: PointerEvent | MouseEvent) => void
    onFold: (id: number) => void
    onCardChange?: (id: number, nextParams: unknown) => void
  } = $props()

  const rows = $derived(Math.max(ports?.inputs.length ?? 0, ports?.outputs.length ?? 0, 1))
  const card = $derived(ports?.card ?? [])
  const rowH = $derived(n.cardRowH && n.cardRowH > 0 ? n.cardRowH : CARD_ROW_H)

  // Local drafts for text/number inputs so typing does not spam ports/undo on every keystroke.
  let drafts = $state<Record<string, string>>({})
  let timers: Record<string, ReturnType<typeof setTimeout>> = {}
  let openSelect = $state<string | null>(null)

  $effect(() => {
    if (!openSelect) return
    const onDocDown = () => {
      openSelect = null
    }
    window.addEventListener('pointerdown', onDocDown)
    return () => window.removeEventListener('pointerdown', onDocDown)
  })

  function selectedLabel(row: CardRow): string {
    const cur = String(row.raw ?? '')
    return row.options?.find((o) => o.value === cur)?.label ?? (row.value || cur)
  }

  function rawText(row: CardRow): string {
    if (row.raw === undefined || row.raw === null) return ''
    return String(row.raw)
  }

  function commitValue(key: string, val: unknown) {
    if (!onCardChange) return
    const base =
      nodeParams && typeof nodeParams === 'object' && !Array.isArray(nodeParams)
        ? (nodeParams as Record<string, unknown>)
        : {}
    onCardChange(n.id, { ...base, [key]: val })
  }

  function onTextInput(row: CardRow, value: string) {
    const key = row.key
    if (!key) return
    drafts = { ...drafts, [key]: value }
    clearTimeout(timers[key])
    timers[key] = setTimeout(() => {
      flushText(row, value)
    }, 280)
  }

  function flushText(row: CardRow, value: string) {
    const key = row.key
    if (!key) return
    clearTimeout(timers[key])
    if (row.widget === 'number') {
      const trimmed = value.trim()
      if (trimmed === '') return
      const num = Number(trimmed)
      if (!Number.isFinite(num)) return
      if (num !== row.raw) commitValue(key, num)
      return
    }
    if (value !== rawText(row)) commitValue(key, value)
  }

  function onInputBlur(row: CardRow) {
    const key = row.key
    if (!key) return
    const val = drafts[key]
    if (val !== undefined) flushText(row, val)
    const next = { ...drafts }
    delete next[key]
    drafts = next
  }

  function stopCanvas(e: Event) {
    e.stopPropagation()
  }

  function onInputKey(e: KeyboardEvent) {
    if (e.key === 'Escape') (e.currentTarget as HTMLElement).blur()
    e.stopPropagation()
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="snode"
  class:snode--sel={selected}
  class:snode--picked={picked}
  class:snode--bad={problems.length > 0 || Boolean(ports?.error)}
  class:snode--folded={n.collapsed}
  class:snode--menu={openSelect !== null}
  data-gkey={n.key}
  style:--c={n.color}
  style:left="{n.x - n.w / 2}px"
  style:top="{n.y - n.h / 2}px"
  style:width="{n.w}px"
  style:height="{n.h}px"
  onpointerdown={onDown}
>
  <div class="snode__head" style:height="{HEAD_H}px" title={problems.join('\n')}>
    <button
      type="button"
      class="snode__fold"
      aria-expanded={!n.collapsed}
      aria-label={n.collapsed ? 'Развернуть ноду' : 'Свернуть ноду'}
      title={n.collapsed ? 'Развернуть' : 'Свернуть в шапку'}
      onpointerdown={(e) => e.stopPropagation()}
      onclick={() => onFold(n.id)}
    >{n.collapsed ? '▸' : '▾'}</button>
    <span class="snode__title">{n.title}</span>
    {#if !n.trusted}<span class="snode__tag" title="Пользовательский код: выполняется только на раннере">раннер</span>{/if}
  </div>
  {#if !n.collapsed}
  {#if card.length}
    <ul class="snode__card" style:height="{card.length * rowH + CARD_PAD_Y}px">
      {#each card as row, i (row.key ?? i)}
        <li style:height="{rowH}px" title="{row.label}: {row.value}">
          <div class="snode__widget" class:snode__widget--ro={!row.widget}>
            <span class="snode__card-label">{row.label}</span>
            {#if row.widget === 'select' && row.key}
              {@const key = row.key}
              <div class="snode__sel-wrap" onpointerdown={stopCanvas}>
                <button
                  type="button"
                  class="snode__ctl snode__ctl--sel"
                  aria-label={row.label}
                  aria-haspopup="listbox"
                  aria-expanded={openSelect === key}
                  onkeydown={(e) => {
                    if (e.key === 'Escape') openSelect = null
                    e.stopPropagation()
                  }}
                  onclick={() => (openSelect = openSelect === key ? null : key)}
                >
                  <span class="snode__sel-text">{selectedLabel(row)}</span>
                  <span class="snode__sel-chev" aria-hidden="true">▾</span>
                </button>
                {#if openSelect === key}
                  <ul class="snode__menu" role="listbox" aria-label={row.label} onwheel={stopCanvas}>
                    {#each row.options ?? [] as opt (opt.value)}
                      {@const active = String(row.raw ?? '') === opt.value}
                      <li role="option" aria-selected={active}>
                        <button
                          type="button"
                          class="snode__opt"
                          class:snode__opt--active={active}
                          onclick={() => {
                            openSelect = null
                            if (!active) commitValue(key, opt.value)
                          }}
                        >
                          {opt.label}
                        </button>
                      </li>
                    {/each}
                  </ul>
                {/if}
              </div>
            {:else if row.widget === 'bool' && row.key}
              <label class="snode__bool" onpointerdown={stopCanvas}>
                <input
                  type="checkbox"
                  aria-label={row.label}
                  checked={Boolean(row.raw)}
                  onkeydown={onInputKey}
                  onchange={(e) => commitValue(row.key!, e.currentTarget.checked)}
                />
                <span>{row.raw ? 'да' : 'нет'}</span>
              </label>
            {:else if (row.widget === 'text' || row.widget === 'number') && row.key}
              <input
                type={row.widget === 'number' ? 'number' : 'text'}
                step="any"
                class="snode__ctl"
                aria-label={row.label}
                value={drafts[row.key] ?? rawText(row)}
                onpointerdown={stopCanvas}
                onkeydown={(e) => {
                  if (e.key === 'Enter') (e.currentTarget as HTMLElement).blur()
                  onInputKey(e)
                }}
                onwheel={stopCanvas}
                oninput={(e) => onTextInput(row, e.currentTarget.value)}
                onblur={() => onInputBlur(row)}
              />
            {:else}
              <span class="snode__card-value">{row.value}</span>
            {/if}
          </div>
        </li>
      {/each}
    </ul>
  {/if}
  <div class="snode__body" style:height="{rows * ROW_H}px">
    <ul class="snode__col">
      {#each ports?.inputs ?? [] as p (p.name)}
        <li style:height="{ROW_H}px">
          <button
            type="button"
            class="snode__dot snode__dot--in"
            class:snode__dot--open={pendingFrom !== null}
            style:--c={portColor(p.type)}
            data-in={p.name}
            data-node={n.id}
            title="{p.name}: {p.type}{p.optional ? ' (необязательно)' : ''}{p.multi ? ' · несколько связей' : ''} · потяните, чтобы отцепить"
            aria-label="Вход {p.name}"
            onpointerdown={(e) => onPort('in', n, p.name, e)}
          ></button>
          <span class="snode__name" class:snode__name--opt={p.optional}>{p.name}</span>
        </li>
      {/each}
    </ul>
    <ul class="snode__col snode__col--out">
      {#each ports?.outputs ?? [] as p (p.name)}
        <li style:height="{ROW_H}px">
          <span class="snode__name">{p.name}</span>
          <button
            type="button"
            class="snode__dot snode__dot--out"
            class:snode__dot--from={pendingFrom?.node === n.id && pendingFrom.port === p.name}
            style:--c={portColor(p.type)}
            data-out={p.name}
            data-node={n.id}
            title="{p.name}: {p.type}"
            aria-label="Выход {p.name}"
            onpointerdown={(e) => onPort('out', n, p.name, e)}
          ></button>
        </li>
      {/each}
    </ul>
  </div>
  {/if}
  {#if ports?.error && !n.collapsed}<p class="snode__err" title={ports.error}>параметры неверны</p>{/if}
</div>

<style>
  /* The whole card is painted in the node's colour, lighter than the field, and raised by its shadow. */
  .snode {
    --card: color-mix(in srgb, var(--c) 9%, var(--pill-bg, #0f0f0f));
    position: absolute;
    box-sizing: border-box;
    border: 1px solid color-mix(in srgb, var(--c) 50%, transparent);
    border-radius: 10px;
    background: var(--card);
    box-shadow:
      0 2px 6px rgba(0, 0, 0, 0.4);
    cursor: move;
    font-size: var(--text-xs, 0.78rem);
  }

  .snode--sel {
    border-color: var(--color-accent, #c9a227);
    box-shadow:
      0 0 0 1px var(--color-accent, #c9a227),
      0 4px 10px rgba(0, 0, 0, 0.5);
  }

  .snode--picked {
    outline: 2px solid #5aa9ff;
  }

  .snode--bad {
    border-color: var(--color-danger, #b54a3a);
  }

  .snode--menu {
    z-index: 25;
  }

  .snode__head {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0 0.6rem;
    border-radius: 9px 9px 0 0;
    background: color-mix(in srgb, var(--c) 45%, var(--color-bg-raised, #1a1a1a));
    color: #fff;
    font-weight: 600;
    overflow: hidden;
  }

  .snode--folded .snode__head {
    border-radius: 9px;
  }

  .snode__fold {
    flex: 0 0 auto;
    width: 1.1rem;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-size: 0.8rem;
    line-height: 1;
    cursor: pointer;
    opacity: 0.8;
  }

  .snode__fold:hover {
    opacity: 1;
  }

  .snode__title {
    flex: 1 1 auto;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .snode__tag {
    flex: 0 0 auto;
    padding: 0 0.35rem;
    border-radius: 999px;
    background: rgba(0, 0, 0, 0.3);
    color: #fff;
    font-size: 0.65rem;
    font-weight: 500;
  }

  /* ComfyUI-style widget rows between the head and the ports (ADR-0005). */
  .snode__card {
    margin: 0;
    padding: 3px 0.45rem;
    box-sizing: border-box;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
    list-style: none;
    display: grid;
    align-content: start;
  }

  .snode__card li {
    display: flex;
    align-items: center;
    padding: 2px 0;
    box-sizing: border-box;
    min-width: 0;
  }

  .snode__widget {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    width: 100%;
    height: 100%;
    padding: 0 0.45rem;
    border-radius: 6px;
    background: rgba(0, 0, 0, 0.3);
    border: 1px solid rgba(255, 255, 255, 0.08);
    box-sizing: border-box;
    min-width: 0;
  }

  .snode__widget:not(.snode__widget--ro):focus-within {
    border-color: color-mix(in srgb, var(--c) 70%, var(--color-accent, #c9a227));
    background: rgba(0, 0, 0, 0.42);
  }

  .snode__widget--ro {
    background: rgba(0, 0, 0, 0.16);
    border-color: rgba(255, 255, 255, 0.04);
  }

  .snode__card-label {
    flex: 0 0 auto;
    max-width: 42%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 0.7rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .snode__card-value {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: right;
    color: var(--color-fg, #ddd);
  }

  .snode__widget .snode__ctl {
    flex: 1 1 auto;
    min-width: 0;
    width: 100%;
    height: 100%;
    min-height: 0;
    margin: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    box-shadow: none;
    color: var(--color-fg, #eee);
    font: inherit;
    font-size: 0.74rem;
    line-height: 1.2;
    text-align: right;
    outline: none;
  }

  .snode__sel-wrap {
    position: relative;
    flex: 1 1 auto;
    min-width: 0;
    height: 100%;
    display: flex;
    align-items: center;
  }

  .snode__widget .snode__ctl--sel {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 0.3rem;
    cursor: pointer;
  }

  .snode__sel-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .snode__sel-chev {
    flex: 0 0 auto;
    font-size: 0.68rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .snode__menu {
    position: absolute;
    top: calc(100% + 5px);
    right: -0.45rem;
    z-index: 30;
    min-width: calc(100% + 0.9rem);
    max-width: 14rem;
    margin: 0;
    padding: 0.25rem;
    list-style: none;
    border: 1px solid var(--color-border, #333);
    border-radius: 8px;
    background: var(--color-bg-raised, #1a1a1a);
    box-shadow: 0 8px 22px rgba(0, 0, 0, 0.55);
    display: grid;
    gap: 2px;
  }

  .snode__menu li {
    display: block;
    padding: 0;
    height: auto;
  }

  .snode__opt {
    display: block;
    width: 100%;
    padding: 0.3rem 0.5rem;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--color-fg, #ddd);
    font: inherit;
    font-size: 0.74rem;
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
  }

  .snode__opt:hover {
    background: var(--color-bg-hover, #2a2a2a);
    color: #fff;
  }

  .snode__opt--active {
    background: color-mix(in srgb, var(--c) 26%, var(--color-bg-raised, #1a1a1a));
    color: #fff;
    font-weight: 600;
  }

  .snode__bool {
    flex: 1 1 auto;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 0.3rem;
    cursor: pointer;
    color: var(--color-fg, #ddd);
    font-size: 0.72rem;
  }

  .snode__bool input {
    margin: 0;
    accent-color: var(--c);
    cursor: pointer;
  }

  .snode__body {
    display: flex;
    justify-content: space-between;
  }

  .snode__col {
    margin: 0;
    padding: 0;
    list-style: none;
    min-width: 0;
  }

  .snode__col li {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }

  .snode__col--out li {
    justify-content: flex-end;
  }

  .snode__name {
    color: var(--color-fg, #ddd);
    white-space: nowrap;
  }

  .snode__name--opt {
    color: var(--color-fg-muted, #9a9a9a);
  }

  /* The dots sit on the node's edge: half outside, so a wire meets the border. */
  .snode__dot {
    flex: 0 0 auto;
    width: 0.8rem;
    height: 0.8rem;
    padding: 0;
    border: 2px solid var(--c);
    border-radius: 50%;
    background: var(--card);
    cursor: crosshair;
  }

  .snode__dot--in {
    margin-left: -0.45rem;
  }

  .snode__dot--out {
    margin-right: -0.45rem;
  }

  .snode__dot:hover,
  .snode__dot--open,
  .snode__dot--from {
    background: var(--c);
  }

  .snode__err {
    margin: 0;
    padding: 0 0.6rem;
    color: var(--color-danger, #b54a3a);
  }
</style>
