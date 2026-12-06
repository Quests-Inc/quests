<script lang="ts">
  import { tick } from 'svelte'
  import { createEntitySearch } from '@/shared/lib/entitySearch.svelte.ts'
  import SearchState from './SearchState.svelte'
  import EmptyState from './EmptyState.svelte'
  import { filterMenuItems } from '@/shared/lib/menuSearch.ts'
  import Icon from './Icon.svelte'

  type CtxItem = {
    entity?: {kind:string;id:number},
    id: string,
    label?: string,
    /** Имя иконки из Icon.svelte; рисуется слева от подписи. */
    icon?: string,
    /** Цвет иконки (css-цвет или var(--…)); без него иконка наследует цвет пункта. */
    color?: string,
    danger?: boolean,
    sep?: boolean,
    checked?: boolean,
    disabled?: boolean,
    children?: CtxItem[],
    /** Следующая панель — сетка n×n, выбор отдаёт `${id}-${столбцы}x${строки}`. */
    grid?: number,
    /** Подменю с полем поиска: пока поле пустое видны `children`, с запросом — совпадения из этого полного списка. */
    search?: CtxItem[],
  }


  let { open = false, x = 0, y = 0, center = false, items = [], onSelect, onClose, anchor = null }: { open: boolean, x: number, y: number, anchor?: HTMLElement | null, /** x — середина якоря: меню встаёт по центру под ним, в пределах экрана. */ center?: boolean, items: CtxItem[], onSelect: (id: string) => void, onClose: () => void } = $props()

  type Branch = { id: string, items: CtxItem[], search?: CtxItem[], grid?: number, left: number, right: number, top: number, query: string }

  let menuEl = $state((null as HTMLDivElement | null))
  let posX = $state(0)
  let posY = $state(0)
  let placed = $state(false)
  /** Открытые подменю по глубине: [0] — от пункта корня, [1] — от пункта в нём и т.д. */
  let branches: Branch[] = $state([])
  let gridOver = $state({ c: 0, r: 0 })
  let gridSize = $state(5)
  const searchedBranch = $derived(branches.findLast(b=>b.query.trim() && b.search?.some(i=>i.entity)))
  const menuSearch = createEntitySearch(() => {
    if (!open || !searchedBranch) return null
    const allowed:Record<string,number[]>={}
    for (const i of searchedBranch.search ?? []) if(i.entity) (allowed[i.entity.kind] ??= []).push(i.entity.id)
    return {q:searchedBranch.query,types:Object.keys(allowed),allowed,limit:40}
  })
  const shownOf = (b: Branch) => {
    if (!b.search || !b.query.trim()) return b.items
    if (b !== searchedBranch) return filterMenuItems(b.search,b.query)
    return (menuSearch.hits ?? []).flatMap(h=>{const item=b.search?.find(i=>i.entity?.kind===h.kind && i.entity.id===h.id);return item?[item]:[]})
  }
  const focusOnMount = (node: HTMLElement) => node.focus({ preventScroll: true })

  const PAD = 8

  function place() {
    const el = menuEl
    if (!el) return
    if (anchor) el.style.minWidth = `${anchor.getBoundingClientRect().width}px`
    const { width, height } = el.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight
    let left = center ? x - width / 2 : x
    let top = y
    if (!center && left + width > vw - PAD) left = x - width
    if (left < PAD) left = PAD
    if (left + width > vw - PAD) left = Math.max(PAD, vw - width - PAD)
    if (top + height > vh - PAD) top = y - height
    if (top < PAD) top = PAD
    if (top + height > vh - PAD) top = Math.max(PAD, vh - height - PAD)
    posX = left
    posY = top
    placed = true
  }

  function openBranch(item: CtxItem, el: HTMLElement, depth: number) {
    if (!item.children?.length && !item.grid) return
    if (branches[depth]?.id === item.id) {
      branches = branches.slice(0, depth + 1)
      return
    }
    const rect = el.getBoundingClientRect()
    gridOver = { c: 0, r: 0 }
    gridSize = Math.min(5, item.grid ?? 5)
    branches = [
      ...branches.slice(0, depth),
      { id: item.id, items: item.children ?? [], search: item.search, grid: item.grid, left: rect.left, right: rect.right, top: rect.top, query: '' },
    ]
  }

  /** Ставит панель подменю рядом с пунктом, от которого оно открыто; при нехватке места — слева, внутрь окна.
   * `size` переставляет сетку, когда она растёт от наведения. */
  function placeSub(node: HTMLElement, anchor: Branch & { size?: number }) {
    const put = (a: Branch) => {
      const { width, height } = node.getBoundingClientRect()
      const vw = window.innerWidth
      const vh = window.innerHeight
      let left = a.right - 6
      let top = a.top
      if (left + width > vw - PAD) left = a.left - width + 6
      if (left < PAD) left = PAD
      if (left + width > vw - PAD) left = Math.max(PAD, vw - width - PAD)
      if (top + height > vh - PAD) top = vh - height - PAD
      if (top < PAD) top = PAD
      node.style.left = `${left}px`
      node.style.top = `${top}px`
      node.classList.add('ctx-menu--placed')
    }
    put(anchor)
    return { update: put }
  }

  function onRowEnter(item: CtxItem, el: HTMLElement, depth: number) {
    if (item.sep || item.disabled) return
    if (item.children?.length || item.grid) openBranch(item, el, depth)
    else branches = branches.slice(0, depth)
  }

  function pick(item: CtxItem) {
    if (item.sep || item.disabled || item.children?.length) return
    onSelect(item.id)
    onClose()
  }

  $effect(() => {
    if (!open) {
      placed = false
      branches = []
      return
    }
    const ax = x
    const ay = y
    void items.length
    posX = ax
    posY = ay
    placed = false
    branches = []
    let cancelled = false
    tick().then(() => {
      if (cancelled) return
      if (!menuEl) {
        requestAnimationFrame(() => {
          if (!cancelled) place()
        })
        return
      }
      place()
      if (anchor) {
        const initial = menuEl.querySelector<HTMLButtonElement>('[aria-checked="true"]')
          ?? menuEl.querySelector<HTMLButtonElement>('button:not(:disabled)')
        initial?.focus()
      }
    })
    const onResize = () => place()
    window.addEventListener('resize', onResize)
    return () => {
      cancelled = true
      window.removeEventListener('resize', onResize)
    }
  })

  $effect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (anchor && ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
        const choices = [...(menuEl?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])]
        if (!choices.length) return
        event.preventDefault()
        const current = choices.indexOf(document.activeElement as HTMLButtonElement)
        const next = event.key === 'Home' ? 0 : event.key === 'End' ? choices.length - 1
          : (current + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length
        choices[next]?.focus()
      } else if (event.key === 'Escape') {
        event.preventDefault()
        onClose()
      }
    }
    const onPointer = (event: { target: any }) => {
      const el = event.target
      if (el instanceof Node && anchor?.contains(el)) return
      if (el instanceof Element && el.closest('.ctx-menu')) return
      onClose()
    }
    window.addEventListener('keydown', onKey)
    window.addEventListener('pointerdown', onPointer, true)
    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('pointerdown', onPointer, true)
    }
  })
</script>

{#snippet rows(list: CtxItem[], depth: number)}
  {@const hasIcons = list.some(i => i.icon)}
  {#each list as item (item.id)}
    {#if item.sep}
      <div class="ctx-menu__sep" role="separator"></div>
    {:else if item.children?.length || item.grid}
      <button
        type="button"
        class="ctx-menu__item ctx-menu__item--branch"
        class:ctx-menu__item--open={branches[depth]?.id === item.id}
        role="menuitem"
        aria-haspopup="menu"
        aria-expanded={branches[depth]?.id === item.id}
        onmouseenter={(e) => onRowEnter(item, e.currentTarget, depth)}
        onclick={(e) => openBranch(item, e.currentTarget, depth)}
      >
        {#if hasIcons}
          <span class="ctx-menu__icon" style:--icon-color={item.color}>{#if item.icon}<Icon name={item.icon} size={14} />{/if}</span>
        {/if}
        <span class="ctx-menu__label">{item.label}</span>
        <span class="ctx-menu__chev" aria-hidden="true">›</span>
      </button>
    {:else}
      <button
        type="button"
        class="ctx-menu__item"
        class:ctx-menu__item--danger={item.danger}
        class:ctx-menu__item--disabled={item.disabled}
        role={item.checked == null ? 'menuitem' : 'menuitemradio'}
        aria-checked={item.checked == null ? undefined : item.checked}
        disabled={item.disabled}
        onmouseenter={(e) => onRowEnter(item, e.currentTarget, depth)}
        onclick={() => pick(item)}
      >
        {#if hasIcons}
          <span class="ctx-menu__icon" style:--icon-color={item.color}>{#if item.icon}<Icon name={item.icon} size={14} />{/if}</span>
        {/if}
        <span class="ctx-menu__label">{item.label}</span>
        {#if item.checked}
          <span class="ctx-menu__mark" aria-hidden="true">✓</span>
        {/if}
      </button>
    {/if}
  {/each}
{/snippet}

{#if open}
  <div
    bind:this={menuEl}
    class="ctx-menu"
    class:ctx-menu--placed={placed}
    style="left: {posX}px; top: {posY}px"
    role="menu"
  >
    {@render rows(items, 0)}
  </div>
  {#each branches as b, i (b.id)}
    {@const shown = shownOf(b)}
    <div class="ctx-menu ctx-menu--sub" class:ctx-menu--grid={b.grid != null} use:placeSub={{ ...b, size: gridSize }} role="menu">
      {#if b.search}
        <input
          class="ctx-menu__search"
          type="search"
          placeholder="Найти…"
          aria-label="Поиск по пунктам"
          bind:value={b.query}
          use:focusOnMount
          onkeydown={(e) => {
            if (e.key === 'Enter' && shown[0]) pick(shown[0])
          }}
        />
        {#if searchedBranch}<SearchState pending={menuSearch.pending} error={menuSearch.error} />{/if}
      {/if}
      {#if b.search && !shown.length}
        <EmptyState variant="inline" title="Ничего не найдено" />
      {/if}
      {#if b.grid}
        <div class="ctx-grid" style:grid-template-columns="repeat({gridSize}, 0.85rem)">
          {#each { length: gridSize } as _, r}
            {#each { length: gridSize } as _, c}
              <button
                type="button"
                class="ctx-grid__cell"
                class:ctx-grid__cell--on={c < gridOver.c && r < gridOver.r}
                aria-label="{c + 1} на {r + 1}"
                onmouseenter={() => {
                  const next = c + 1
                  const down = r + 1
                  gridOver = { c: next, r: down }
                  const max = b.grid ?? gridSize
                  if ((next === gridSize || down === gridSize) && gridSize < max) gridSize += 1
                }}
                onclick={() => { onSelect(`${b.id}-${c + 1}x${r + 1}`); onClose() }}
              ></button>
            {/each}
          {/each}
        </div>
        <div class="ctx-grid__label">{gridOver.c ? `${gridOver.c} × ${gridOver.r}` : 'Размер'}</div>
      {:else}
        {@render rows(shown, i + 1)}
      {/if}
    </div>
  {/each}
{/if}

<style>
  .ctx-menu__search {
    box-sizing: border-box;
    width: 100%;
    margin: 0 0 0.25rem;
    padding: 0.3rem 0.5rem;
    border: 1px solid var(--color-border, #333);
    border-radius: max(0px, calc(var(--radius-lg, 12px) - 0.25rem));
    background: var(--color-bg, #121212);
    color: inherit;
    font: inherit;
  }

  .ctx-menu {
    position: fixed;
    z-index: 80;
    min-width: 11.5rem;
    max-width: min(22rem, calc(100vw - 16px));
    max-height: calc(100vh - 16px);
    overflow-y: auto;
    padding: 0.25rem;
    border: 1px solid var(--color-border-strong, #4a4a4a);
    border-radius: var(--radius-lg, 12px);
    background: var(--color-bg-raised, #1a1a1a);
    box-shadow: 0 10px 28px color-mix(in srgb, #000 40%, transparent);
    opacity: 0;
    visibility: hidden;
    pointer-events: none;
  }

  .ctx-menu--sub {
    z-index: 81;
  }

  /* Сетка размера сама задаёт ширину панели: общая min-width меню оставляла пустое поле справа. */
  .ctx-menu--grid {
    width: max-content;
    min-width: 0;
    max-width: none;
  }

  .ctx-menu--placed {
    opacity: 1;
    visibility: visible;
    pointer-events: auto;
  }

  .ctx-menu__item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    width: 100%;
    border: 0;
    background: transparent;
    color: var(--color-fg, #e8e8e8);
    text-align: left;
    padding: 0.4rem 0.55rem;
    font: inherit;
    font-size: var(--text-sm, 0.875rem);
    cursor: pointer;
    border-radius: var(--radius-md, 4px);
  }

  .ctx-menu__label {
    min-width: 0;
    /* Пункт с иконкой — три флекс-ребенка: подпись растёт и прижимается к иконке, галочка остаётся справа. */
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ctx-menu__item:hover,
  .ctx-menu__item--open {
    background: var(--color-bg-hover, #2a2a2a);
  }

  .ctx-menu__item--danger {
    color: var(--color-danger, #b54a3a);
  }

  .ctx-menu__item--danger:hover {
    background: color-mix(in srgb, var(--color-danger, #b54a3a) 14%, transparent);
  }

  .ctx-menu__item--disabled,
  .ctx-menu__item--disabled:hover {
    opacity: 0.45;
    background: transparent;
    cursor: default;
  }

  /* Слот под иконку: если в панели есть хоть одна иконка, место под неё держат все пункты — сетка не ломается.
     Цвет приходит пунктом (--icon-color), иначе иконка наследует цвет пункта. */
  .ctx-menu__icon {
    display: inline-flex;
    justify-content: center;
    flex: none;
    width: 1rem;
    color: var(--icon-color, inherit);
    opacity: 0.75;
  }

  .ctx-menu__chev,
  .ctx-menu__mark {
    flex: none;
    opacity: 0.6;
  }

  .ctx-grid {
    display: grid;
    gap: 2px;
    padding: 0.15rem;
  }
  .ctx-grid__cell {
    width: 0.85rem;
    height: 0.85rem;
    padding: 0;
    border: 1px solid var(--color-border-strong, #4a4a4a);
    border-radius: 2px;
    background: transparent;
    cursor: pointer;
  }
  .ctx-grid__cell--on {
    border-color: var(--color-accent, #c9a227);
    background: color-mix(in srgb, var(--color-accent, #c9a227) 35%, transparent);
  }
  .ctx-grid__label {
    padding: 0.15rem 0.2rem 0.05rem;
    color: var(--color-fg-muted, #9a9a9a);
    font-size: var(--text-sm, 0.875rem);
    text-align: center;
  }

  .ctx-menu__sep {
    height: 1px;
    margin: 0.3rem 0.35rem;
    background: var(--color-border, #333);
  }
</style>
