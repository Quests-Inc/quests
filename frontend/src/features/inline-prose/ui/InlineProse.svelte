<script lang="ts">
  import { tick } from 'svelte'
  import { flattenAttachmentIndex, attachmentCatalog } from '@/entities/attachment'
  import { noteCatalog } from '@/entities/note'
  import { questCatalog } from '@/entities/quest'
  import { MentionTextarea } from '@/entities/template'
  import { growTextarea } from '@/shared/lib/autoGrow.ts'
  import { caretOffsetFromPoint, mapRenderedOffsetToSource, placeTextareaCaret } from '@/shared/lib/mdCaretMap.ts'
  import MarkdownBody from '@/shared/ui/MarkdownBody.svelte'

  /**
   * Просмотр markdown, который по двойному клику становится редактором заметок
   * (упоминания, пары, подсветка). Esc и клик снаружи сохраняют и возвращают просмотр.
   */
  let {
    source = '',
    display = undefined,
    class: className = '',
    labels = {},
    values = {},
    host,
    typing = false,
    questlines = [],
    onRef,
    onCommit,
  }: {
    source?: string
    /** Текст на экране, если он ещё допечатывается. Правится всё равно `source`. */
    display?: string
    class?: string
    labels?: Record<string, string>
    values?: Record<string, string>
    host?: { kind: string; id: number }
    typing?: boolean
    questlines?: { id: number; title?: string; color?: string | null }[]
    onRef?: (kind: string, id: number, path?: string) => void
    onCommit: (text: string) => Promise<unknown> | unknown
  } = $props()

  let editing = $state(false)
  let draft = $state('')
  let busy = $state(false)
  let root = $state<HTMLElement | null>(null)
  let previewEl = $state<HTMLElement | null>(null)
  let editEl = $state<HTMLTextAreaElement | null>(null)

  const shown = $derived(display ?? source)
  const notes = $derived(noteCatalog.list)
  const attachments = $derived(flattenAttachmentIndex(attachmentCatalog.index).filter((a: { hidden?: boolean }) => !a.hidden))

  function mdRoot() {
    return previewEl?.querySelector('.md') ?? previewEl
  }

  async function open(event: MouseEvent) {
    if (typing || editing) return
    const target = event.target
    if (target instanceof Element && target.closest('a, button, input, textarea, [role="button"]')) return
    event.preventDefault()
    let offset = source.length
    const rootMd = mdRoot()
    if (event && rootMd) {
      const rendered = rootMd.textContent ?? ''
      offset = mapRenderedOffsetToSource(source, rendered, caretOffsetFromPoint(rootMd, event.clientX, event.clientY))
    }
    draft = source
    editing = true
    await tick()
    requestAnimationFrame(() => {
      if (editEl) placeTextareaCaret(editEl, offset)
    })
  }

  async function commit() {
    if (!editing || busy) return
    const next = draft
    if (next === source) {
      editing = false
      return
    }
    busy = true
    try {
      await onCommit(next)
      editing = false
    } catch {
      /* ошибку уже показал запрос; поле остаётся, чтобы текст не пропал */
    } finally {
      busy = false
    }
  }

  function onKey(event: KeyboardEvent) {
    if (event.key !== 'Escape') return
    event.preventDefault()
    event.stopPropagation()
    void commit()
  }

  $effect(() => {
    if (!editing) return
    const onPointer = (event: PointerEvent) => {
      const target = event.target
      if (target instanceof Node && root?.contains(target)) return
      void commit()
    }
    window.addEventListener('pointerdown', onPointer, true)
    return () => window.removeEventListener('pointerdown', onPointer, true)
  })

  $effect(() => {
    void draft
    const ta = editEl
    if (!editing || !ta) return
    const scroller = ta.closest('.detail') as HTMLElement | null
    const run = () => growTextarea(ta, scroller)
    void tick().then(() => {
      run()
      requestAnimationFrame(run)
    })
    document.fonts?.ready?.then(run)
    let lastW = ta.clientWidth
    const ro = new ResizeObserver((entries) => {
      const w = entries[0].contentRect.width
      if (Math.abs(w - lastW) < 0.5) return
      lastW = w
      run()
    })
    ro.observe(ta)
    return () => ro.disconnect()
  })
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class={['iprose', className]}
  class:iprose--empty={!shown.trim() && !editing}
  bind:this={root}
  title={editing || typing ? undefined : 'Двойной клик — править'}
  ondblclick={open}
>
  {#if editing}
    <MentionTextarea
      class="iprose__edit"
      bind:value={draft}
      bind:el={editEl}
      quests={questCatalog.list}
      {questlines}
      {notes}
      {attachments}
      {host}
      rows={1}
      disabled={busy}
      ariaLabel="Описание"
      placeholder="Markdown. @название — ссылка."
      onkeydown={onKey}
    />
  {:else}
    <div class="iprose__view" bind:this={previewEl}>
      {#if shown.trim()}
        <MarkdownBody source={shown} {labels} {onRef} {typing} {values} {host} />
      {:else if !typing}
        <p class="iprose__hint">Двойной клик — добавить описание</p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .iprose {
    min-width: 0;
    max-width: 100%;
    /* block__body носит pre-wrap: переносы шаблона иначе становятся пустой строкой под текстом. */
    white-space: normal;
  }

  /* Пустое описание оставляет место в сетке шага, но без плашки. */
  .iprose.iprose--empty {
    background: none;
    box-shadow: none;
    padding: 0.1rem 0;
  }

  .iprose:not(:focus-within) {
    cursor: text;
  }

  .iprose__hint {
    margin: 0;
    color: var(--color-fg-subtle, #6e6e6e);
    font-family: var(--font-ui, sans-serif);
    font-size: var(--text-sm, 0.875rem);
  }

  /* Поле упоминаний рисует свой прямоугольник. Здесь фон — плашка описания. */
  .iprose :global(.mention-field),
  .iprose :global(.mention-field--hl) {
    background: transparent;
    border-radius: 0;
  }

  .iprose :global(textarea.iprose__edit) {
    width: 100%;
    min-height: 0;
    resize: none;
    overflow: hidden;
    padding: 0;
    border: 0;
    border-radius: 0;
    box-shadow: none;
    background: transparent;
    color: inherit;
    font-family: var(--font-mono, ui-monospace, monospace);
    font-size: 0.85rem;
    line-height: 1.5;
  }

  .iprose :global(textarea.iprose__edit:focus) {
    outline: none;
  }
</style>
