<script lang="ts">
  import { tick } from 'svelte'
  import { suggestions, completeKey, completeToken } from '@/shared/lib/searchFlags.ts'

  /** Suggestions under a search box for `@filter` keys and `key:…` values, plus unknown-value warnings. */
  let {
    value,
    spec,
    parsed,
    onPick,
  }: {
    value: string
    spec: Record<string, any>
    parsed: { unknown: string[] }
    onPick: (next: string) => void
  } = $props()

  let rootEl: HTMLDivElement | null = $state(null)
  let listEl: HTMLDivElement | null = $state(null)
  let activeIdx = $state(0)
  let dismissedFor = $state<string | null>(null)

  let rawHints = $derived(suggestions(value, spec))
  let hints = $derived(dismissedFor === value ? null : rawHints)

  $effect(() => {
    void value
    if (dismissedFor !== null && dismissedFor !== value) dismissedFor = null
  })

  $effect(() => {
    const count = hints?.items.length ?? 0
    if (count === 0) {
      activeIdx = 0
      return
    }
    if (activeIdx >= count) activeIdx = 0
  })

  // Reset cursor to the first item whenever the suggestion list changes (e.g. `@` → `status:`).
  $effect(() => {
    void hints?.mode
    void hints?.key
    void hints?.items.map((i) => i.id).join('\0')
    activeIdx = 0
  })

  function pick(id: string) {
    if (!hints) return
    if (hints.mode === 'key') onPick(completeKey(value, id, hints.neg))
    else onPick(completeToken(value, hints.key, id, hints.neg))
  }

  function scrollActiveIntoView() {
    void tick().then(() => {
      const el = listEl?.children[activeIdx] as HTMLElement | undefined
      el?.scrollIntoView({ block: 'nearest' })
    })
  }

  function belongsToActiveInput(): boolean {
    if (!rootEl || rootEl.offsetParent === null) return false
    const active = document.activeElement
    if (!active) return false
    if (rootEl.contains(active)) return true
    if (active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement) {
      if (active.value === value) return true
      // RunnersPage passes normalizeRunnerQuery(search) (`key=` → `key:`).
      if (active.value.replace(/(^|\s)(-?[\p{L}]+)=/gu, '$1$2:') === value) return true
    }
    return false
  }

  $effect(() => {
    if (!hints || hints.items.length === 0) return
    const onKey = (e: KeyboardEvent) => {
      if (!hints || hints.items.length === 0) return
      if (!belongsToActiveInput()) return
      if (e.metaKey || e.ctrlKey || e.altKey) return
      const n = hints.items.length
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        e.stopPropagation()
        activeIdx = (activeIdx + 1) % n
        scrollActiveIntoView()
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        e.stopPropagation()
        activeIdx = (activeIdx - 1 + n) % n
        scrollActiveIntoView()
      } else if (e.key === 'Enter' || e.key === 'Tab') {
        const chosen = hints.items[activeIdx]
        if (!chosen) return
        e.preventDefault()
        e.stopPropagation()
        pick(chosen.id)
      } else if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        dismissedFor = value
      }
    }
    document.addEventListener('keydown', onKey, true)
    return () => document.removeEventListener('keydown', onKey, true)
  })
</script>

{#if hints || parsed.unknown.length}
  <div class="fh" role="listbox" aria-label="Фильтры" bind:this={rootEl}>
    {#if hints}
      <div class="fh__list" bind:this={listEl}>
        {#each hints.items as f, i (f.id)}
          <button
            type="button"
            class="fh__item"
            class:fh__item--active={i === activeIdx}
            role="option"
            aria-selected={i === activeIdx}
            onpointerenter={() => (activeIdx = i)}
            onmousedown={(e) => e.preventDefault()}
            onclick={() => pick(f.id)}
          >
            <span class="fh__tok">
              {#if hints.mode === 'key'}
                <span class="fh__key">{hints.neg ? '-' : ''}{f.id}:</span>
              {:else}
                <span class="fh__prefix">{hints.neg ? '-' : ''}{hints.key}:</span><span class="fh__val">{f.id}</span>
              {/if}
            </span>
            <span class="fh__label" title={f.label}>{f.label}</span>
          </button>
        {/each}
      </div>
    {:else}
      <span class="fh__warn">Не понимаю: {parsed.unknown.join(', ')}</span>
    {/if}
  </div>
{/if}

<style>
  .fh {
    padding: 0.25rem 0.55rem 0.4rem;
  }

  .fh__list {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg-elevated, var(--color-bg-subtle, rgba(255, 255, 255, 0.03)));
    overflow-y: auto;
    max-height: 14rem;
    padding: 0.2rem 0;
  }

  .fh__item {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: baseline;
    gap: 0.65rem;
    width: 100%;
    padding: 0.28rem 0.55rem;
    border: 0;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    transition: background 100ms ease;
  }

  .fh__item:hover,
  .fh__item--active {
    background: var(--color-bg-hover, rgba(255, 255, 255, 0.08));
  }

  .fh__item--active {
    box-shadow: inset 2px 0 0 var(--color-accent, #c9a227);
  }

  .fh__tok {
    font-family: var(--font-mono, monospace);
    font-size: 0.74rem;
    white-space: nowrap;
  }

  .fh__key {
    color: var(--color-accent, #c9a227);
  }

  .fh__prefix {
    color: var(--color-fg-subtle, #6e6e6e);
  }

  .fh__val {
    color: var(--color-fg, #e8e8e8);
  }

  .fh__label {
    font-family: var(--font-ui, sans-serif);
    font-size: 0.7rem;
    color: var(--color-fg-subtle, #888);
    text-align: right;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .fh__warn {
    display: block;
    font-size: 0.72rem;
    color: var(--color-danger, #b54a3a);
  }
</style>
