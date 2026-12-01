<script lang="ts">
  import type { Snippet } from 'svelte'
  import { searchEntities } from '@/shared/api/entitySearch.ts'
  import { ENTITY_COLORS } from '@/shared/lib/entityColors.ts'
  import { listValues } from '@/shared/api/client.ts'
  import { proseValue } from '@/shared/lib/valueText.ts'
  import { completeText, textCompletionToken, type TextToken } from '@/shared/lib/textCompletion.ts'
  import InsertScriptModal from './InsertScriptModal.svelte'
  import { activeMentionToken, applyMention, mentionScope } from '@/shared/lib/mentionSuggest.ts'
  import { pairBackspace, pairKey, type PairEdit } from '@/shared/lib/autoPair.ts'
  import { highlightMarkdown } from '@/shared/lib/mdHighlight.ts'
  import { caretXY, placePopup } from '@/shared/lib/caretXY.ts'
  import { templateStore } from '../model/templatesStore.svelte.ts'

  let {
    value = $bindable(''),
    quests = [],
    questlines = [],
    notes = [],
    attachments = [],
    placeholder = '',
    rows = 3,
    class: className = '',
    disabled = false,
    ariaLabel = '',
    allowedKinds = [],
    host,
    placement = 'below',
    highlight = true,
    pairs = true,
    el = $bindable(null),
    onkeydown,
    oninput,
    oncontextmenu,
    ghost = '',
    draft = null,
    children,
  }: {
    value?: string,
    quests?: any[],
    questlines?: any[],
    notes?: any[],
    attachments?: any[],
    placeholder?: string,
    rows?: number,
    class?: string,
    disabled?: boolean,
    ariaLabel?: string,
    allowedKinds?: string[],
    host?: { kind: string; id: number },
    placement?: 'below' | 'inside',
    /** Colour the markdown and our inserts as they are typed (a layer under the field). Off for fields of references only. */
    highlight?: boolean,
    /** Close `*` `**` `{{` `(` `[` … by itself while typing. */
    pairs?: boolean,
    el?: HTMLTextAreaElement | null,
    onkeydown?: (event: KeyboardEvent) => void,
    oninput?: (event: Event) => void,
    oncontextmenu?: (event: MouseEvent) => void,
    /** Серое продолжение после каретки. В текст попадает только по Tab. */
    ghost?: string,
    /** Кусок показанного текста, который ещё черновик: красится отдельно. */
    draft?: { start: number; length: number } | null,
    children?: Snippet,
  } = $props()

  let mentionOpen = $state(false)
  let mentionItems = $state(([] as any[]))
  let mentionIndex = $state(0)
  let mentionToken = $state((null as { query: string, start: number } | null))

  export function revealMentions() {
    const ta = el
    if (!ta) return
    refreshMentions(ta.selectionStart ?? ta.value.length)
  }

  let completion = $state<TextToken | null>(null)
  let insertOpen = $state(false)
  let insertRange = { start: 0, end: 0 }
  let insertId = $state(0)
  let completionSeq = 0
  async function refreshCompletion(token: TextToken) {
    const seq = ++completionSeq
    try {
      const items = token.kind === 'script'
        ? (await searchEntities({q:token.query,types:['script'],filters:[{key:'purpose',values:['embed']}],limit:8})).hits.map((s) => ({ kind: 'script', id: s.id, title: s.title, label: '', hint: `№${s.id}`, insertion: `script=${s.id}` }))
        : (await listValues(host?.kind ?? 'workspace', host?.id ?? 0)).effective.filter((v) => v.name.startsWith(token.query)).map((v, i) => ({ kind: 'value', id: i, title: v.name, label: '', hint: v.error ? 'ошибка' : v.value == null ? '' : proseValue(v.type, v.value), insertion: `{{${v.name}}}` }))
      if (seq !== completionSeq) return
      mentionItems = items.slice(0, 8)
      mentionIndex = 0
      mentionOpen = mentionItems.length > 0
    } catch { if (seq === completionSeq) mentionOpen = false }
  }
  function refreshMentions(caret: number) {
    const text = el?.value ?? value
    completionSeq++
    completion = allowedKinds.length ? null : textCompletionToken(text, caret)
    if (completion) { mentionOpen = false; void refreshCompletion(completion); return }
    const token = activeMentionToken(text, caret)
    if (!token) {
      mentionOpen = false
      mentionToken = null
      return
    }
    mentionToken = token
    mentionItems = []
    mentionOpen = false
    const seq = completionSeq
    const scope = mentionScope(token.query)
    const types = scope.types ?? (allowedKinds.length ? allowedKinds : ['quest','step','questline','note','attachment','template','script','event'])
    // The script scope is embed-only; other kinds are limited only by normal access checks.
    void searchEntities({q:scope.q,types,limit:8,filters:[{kind:'script',key:'purpose',values:['embed']}]}).then(page => {
      if (seq !== completionSeq || mentionToken?.start !== token.start || mentionToken?.query !== token.query) return
      const labels: Record<string,string> = {quest:'квест',step:'шаг',questline:'квестлайн',note:'заметка',attachment:'файл',template:'шаблон',script:'скрипт',event:'событие'}
      mentionItems = page.hits.map(h=>({kind:h.kind,id:h.id,title:h.title,label:labels[h.kind] ?? h.kind,hint:`${h.kind}=${h.id}`}))
      mentionIndex = 0
      mentionOpen = mentionItems.length > 0
    }).catch(() => { if (seq === completionSeq) mentionOpen = false })
  }

  /** The list follows the caret: a click or an arrow away from `@` / `{{` / `script=` closes it. */
  function syncMentionToCaret() {
    const ta = el
    if (!ta) return
    caretAt = ta.selectionStart ?? 0
    if (document.activeElement !== ta) return
    const start = ta.selectionStart ?? 0
    const end = ta.selectionEnd ?? start
    const token = start === end ? activeMentionToken(ta.value, start) : null
    const comp = start === end && !allowedKinds.length ? textCompletionToken(ta.value, start) : null
    if (!token && !comp) {
      if (!mentionOpen && !mentionToken && !completion) return
      mentionOpen = false
      mentionToken = null
      completion = null
      completionSeq++
      return
    }
    if (token && mentionToken?.start === token.start && mentionToken.query === token.query) return
    if (comp && completion?.kind === comp.kind && completion.start === comp.start && completion.query === comp.query) return
    refreshMentions(start)
  }

  function onFieldInput(event: Event) {
    const node = (event.currentTarget as HTMLTextAreaElement)
    refreshMentions(node.selectionStart ?? value.length)
    oninput?.(event)
  }

  function pickMention(item: { kind: any; id: any; insertion?: string }) {
    if (!item || (!mentionToken && !completion)) return
    if (item.kind === 'script' && mentionToken) {
      insertRange = { start: mentionToken.start, end: mentionToken.start + mentionToken.query.length + 1 }
      insertId = item.id
      mentionOpen = false
      mentionToken = null
      completion = null
      completionSeq++
      insertOpen = true
      return
    }
    const { text: nextText, caret } = completion && item.insertion ? completeText(value, completion, item.insertion) : applyMention(value, mentionToken!, item)
    value = nextText
    mentionOpen = false
    mentionToken = null
    completion = null
    completionSeq++
    queueMicrotask(() => {
      el?.focus()
      el?.setSelectionRange(caret, caret)
    })
  }

  // Arrow keys move the active row; the list scrolls by itself so that row stays in view (only the list, never the page behind it).
  let listEl = $state(null as HTMLUListElement | null)
  $effect(() => {
    void mentionIndex
    const ul = listEl
    if (!mentionOpen || !ul) return
    queueMicrotask(() => {
      const row = ul.querySelector<HTMLElement>('.mentions__opt--on')?.closest('li')
      if (!row) return
      if (row.offsetTop < ul.scrollTop) ul.scrollTop = row.offsetTop
      else if (row.offsetTop + row.offsetHeight > ul.scrollTop + ul.clientHeight) ul.scrollTop = row.offsetTop + row.offsetHeight - ul.clientHeight
    })
  })

  // The suggestion list stands at the caret: under its line, or above it when the screen leaves too little room below.
  let popupStyle = $state('')
  const POPUP = { w: 384, rowH: 34, maxH: 192 }
  $effect(() => {
    void value
    const n = mentionItems.length
    const ta = el
    const wrap = ta?.parentElement
    if (!mentionOpen || !ta || !wrap) {
      popupStyle = ''
      return
    }
    const c = caretXY(ta)
    if (!c) {
      popupStyle = ''
      return
    }
    const y = ta.offsetTop + c.top - ta.scrollTop
    const r = ta.getBoundingClientRect()
    const screenY = r.top + c.top - ta.scrollTop
    const p = placePopup(
      { left: ta.offsetLeft + c.left - ta.scrollLeft, top: y, height: c.height },
      { w: wrap.offsetWidth, h: wrap.offsetHeight },
      { w: POPUP.w, h: Math.min(POPUP.maxH, n * POPUP.rowH + 10) },
      { below: window.innerHeight - (screenY + c.height), above: screenY }
    )
    popupStyle = `left:${p.left}px;width:${p.width}px;right:auto;margin:0;${p.top != null ? `top:${p.top}px;bottom:auto` : `bottom:${p.bottom}px;top:auto`}`
  })

  // Highlighting: a layer under a transparent field, with the field's own font and padding copied to it.
  const markdownField = $derived(highlight && !allowedKinds.length)
  const MAX_HIGHLIGHT = 80_000
  let layer = $state(null as HTMLDivElement | null)
  let ghostLayer = $state(null as HTMLDivElement | null)
  let caretAt = $state(0)
  const escHtml = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
  const layerHtml = $derived.by(() => {
    if (!markdownField || value.length > MAX_HIGHLIGHT) return ''
    const mark = draft
    if (mark && mark.start >= 0 && mark.start + mark.length <= value.length) {
      const a = mark.start
      const b = a + mark.length
      return highlightMarkdown(value.slice(0, a)) + `<span class="mdh-draft">${escHtml(value.slice(a, b))}</span>` + highlightMarkdown(value.slice(b))
    }
    return highlightMarkdown(value)
  })
  function ghostPad(prev: string, extra: string) {
    if (/^[,.;:!?…—-]/.test(extra)) return ''
    return prev && !/\s/.test(prev) ? ' ' : ''
  }
  const ghostLead = $derived.by(() => {
    const at = Math.max(0, Math.min(caretAt, value.length))
    const prev = at > 0 ? value[at - 1] : ''
    return ghostPad(prev, ghost) + ghost
  })
  let ghostStyle = $state('')
  $effect(() => {
    const ta = el
    const text = ghost
    if (!ta || !text) return
    const place = () => {
      const c = caretXY(ta)
      if (!c) return
      const cs = getComputedStyle(ta)
      const room = Math.max(0, ta.clientWidth - c.left - 4)
      ghostStyle = `top:${ta.offsetTop + c.top - ta.scrollTop}px;left:${ta.offsetLeft + c.left - ta.scrollLeft}px;max-width:${room}px;font:${cs.font};line-height:${cs.lineHeight}`
    }
    place()
    ta.addEventListener('scroll', place)
    return () => ta.removeEventListener('scroll', place)
  })
  const useLayer = $derived(markdownField && value.length <= MAX_HIGHLIGHT)

  function syncLayer() {
    const ta = el
    if (!ta) return
    const cs = getComputedStyle(ta)
    const bars = ta.offsetWidth - ta.clientWidth - parseFloat(cs.borderLeftWidth) - parseFloat(cs.borderRightWidth)
    for (const lay of [layer, ghostLayer]) {
      if (!lay) continue
      const set = lay.style
      // The layer sits exactly over the field's box, whatever else the wrapper holds (the «insert script» button, a hint).
      set.top = `${ta.offsetTop}px`
      set.left = `${ta.offsetLeft}px`
      set.width = `${ta.offsetWidth}px`
      set.height = `${ta.offsetHeight}px`
      set.font = cs.font
      set.letterSpacing = cs.letterSpacing
      set.lineHeight = cs.lineHeight
      set.tabSize = cs.tabSize
      set.textTransform = cs.textTransform
      set.paddingTop = cs.paddingTop
      set.paddingLeft = cs.paddingLeft
      set.paddingBottom = cs.paddingBottom
      // The field's scrollbar narrows its text; the layer has none, so it gives the same width away.
      set.paddingRight = `${parseFloat(cs.paddingRight) + Math.max(0, bars)}px`
      set.borderWidth = cs.borderWidth
      set.borderRadius = cs.borderRadius
      set.backgroundColor = lay === layer && cs.backgroundColor !== 'rgba(0, 0, 0, 0)' ? cs.backgroundColor : ''
      lay.scrollTop = ta.scrollTop
      lay.scrollLeft = ta.scrollLeft
    }
  }
  $effect(() => {
    void layerHtml
    void useLayer
    void ghost
    void caretAt
    if (!useLayer) return
    syncLayer()
  })
  $effect(() => {
    const ta = el
    if (!ta || !useLayer) return
    const ro = new ResizeObserver(() => syncLayer())
    ro.observe(ta)
    return () => ro.disconnect()
  })
  $effect(() => {
    document.addEventListener('selectionchange', syncMentionToCaret)
    return () => document.removeEventListener('selectionchange', syncMentionToCaret)
  })

  /** Apply a pair edit through the browser's own typing, so Ctrl+Z still undoes it. */
  function applyPair(edit: PairEdit) {
    const ta = el
    if (!ta) return
    if (edit.kind === 'edit') {
      ta.setSelectionRange(edit.start, edit.end)
      const done = edit.text ? document.execCommand('insertText', false, edit.text) : document.execCommand('delete')
      if (!done) {
        ta.setRangeText(edit.text, edit.start, edit.end, 'end')
        value = ta.value
      }
      ta.setSelectionRange(edit.caret, edit.selEnd ?? edit.caret)
    } else {
      ta.setSelectionRange(edit.caret, edit.caret)
    }
    refreshMentions(ta.selectionStart ?? edit.caret)
  }

  function onFieldKeydown(event: KeyboardEvent) {
    if (pairs && markdownField && !disabled && !event.isComposing && !event.ctrlKey && !event.metaKey && !event.altKey && el && event.key === 'Backspace') {
      const edit = pairBackspace(el.value, el.selectionStart ?? 0, el.selectionEnd ?? 0)
      if (edit) {
        event.preventDefault()
        applyPair(edit)
        return
      }
    }
    if (pairs && markdownField && !disabled && !mentionOpen && !event.isComposing && !event.ctrlKey && !event.metaKey && !event.altKey && el) {
      const a = el.selectionStart ?? 0
      const b = el.selectionEnd ?? a
      const edit = pairKey(el.value, a, b, event.key)
      if (edit) {
        event.preventDefault()
        applyPair(edit)
        return
      }
    }
    if (mentionOpen) {
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        mentionIndex = (mentionIndex + 1) % mentionItems.length
        return
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        mentionIndex = (mentionIndex - 1 + mentionItems.length) % mentionItems.length
        return
      }
      if (event.key === 'Enter' || event.key === 'Tab') {
        event.preventDefault()
        pickMention(mentionItems[mentionIndex])
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        mentionOpen = false
        mentionToken = null
        completion = null
        completionSeq++
        return
      }
    }
    onkeydown?.(event)
  }
</script>

<div
  class={['mention-field', placement === 'inside' && 'mention-field--inside', useLayer && 'mention-field--hl']}
>
  {#if useLayer}
    <div class="mdh-layer" bind:this={layer} aria-hidden="true">    {@html layerHtml}</div>
  {/if}
  {#if ghost && !mentionOpen && useLayer}
    <div class="ghost-layer" bind:this={ghostLayer} aria-hidden="true">{value.slice(0, Math.max(0, Math.min(caretAt, value.length)))}<span class="mdh-ghost">{ghostLead}</span></div>
  {/if}
  {#if ghost && !mentionOpen && !useLayer}
    <span class="ghost" style={ghostStyle}>{ghostLead}</span>
  {/if}
  <textarea
    aria-label={ariaLabel || undefined}
    bind:this={el}
    bind:value
    {rows}
    {placeholder}
    {disabled}
    class={className}
    oninput={onFieldInput}
    onkeydown={onFieldKeydown}
    oncontextmenu={oncontextmenu}
    onscroll={syncLayer}
  ></textarea>
  {@render children?.()}
  {#if mentionOpen}
    <ul class="mentions" role="listbox" style={popupStyle || undefined} bind:this={listEl}>
      {#each mentionItems as item, i (`${item.kind}:${item.id}`)}
        <li>
          <button
            type="button"
            class="mentions__opt"
            class:mentions__opt--on={i === mentionIndex}
            role="option"
            aria-selected={i === mentionIndex}
            onmousedown={(e) => e.preventDefault()}
            onclick={() => pickMention(item)}
          >
            {#if item.label}<span class="mentions__kind" style:color={ENTITY_COLORS[item.kind as keyof typeof ENTITY_COLORS] ?? 'var(--color-info, #5a8a9a)'}>{item.label}</span>{/if}
            <span class="mentions__title">{item.title}</span>
            {#if item.hint}<span class="mentions__hint">{item.hint}</span>{/if}
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>
<InsertScriptModal open={insertOpen} selectedId={insertId} onClose={() => (insertOpen = false)} onInsert={(text) => {
  const caret = insertRange.start + text.length
  value = value.slice(0, insertRange.start) + text + value.slice(insertRange.end)
  queueMicrotask(() => { el?.focus(); el?.setSelectionRange(caret, caret) })
}} />

<style>
  .mention-field {
    position: relative;
    display: block;
    width: 100%;
  }

  .mention-field--inside {
    height: 100%;
    min-height: 18rem;
  }

  .mdh-layer {
    position: absolute;
    box-sizing: border-box;
    overflow: hidden;
    border: 1px solid transparent;
    color: var(--color-fg, #e8e8e8);
    white-space: pre-wrap;
    overflow-wrap: break-word;
    pointer-events: none;
  }

  /* The field itself stays, but its glyphs are drawn by the layer under it (the caret and the selection are the field's). */
  .mention-field--hl {
    background: var(--color-bg, #121212);
    border-radius: var(--radius-sm, 2px);
  }

  .mention-field--hl textarea {
    position: relative;
    background: transparent !important;
    color: transparent !important;
    -webkit-text-fill-color: transparent;
    caret-color: var(--color-fg, #e8e8e8);
  }

  .ghost {
    position: absolute;
    z-index: 2;
    pointer-events: none;
    overflow: hidden;
    color: var(--color-fg-muted, #9a9a9a);
    white-space: pre;
    font: inherit;
  }

  .ghost-layer {
    position: absolute;
    z-index: 1;
    box-sizing: border-box;
    overflow: hidden;
    border: 1px solid transparent;
    color: transparent;
    white-space: pre-wrap;
    overflow-wrap: break-word;
    pointer-events: none;
  }

  .ghost-layer :global(.mdh-ghost) {
    color: var(--color-fg-muted, #9a9a9a);
  }

  .mention-field :global(.mdh-draft) {
    color: var(--color-accent, #c9a227);
  }

  .mention-field--hl textarea::selection {
    color: transparent;
    -webkit-text-fill-color: transparent;
    background: color-mix(in srgb, var(--color-accent, #c9a227) 35%, transparent);
  }

  textarea {
    display: block;
    width: 100%;
    box-sizing: border-box;
    resize: vertical;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 2px);
    background: var(--color-bg, #121212);
    color: inherit;
    padding: 0.55rem 0.65rem;
    font: inherit;
  }

  .mention-field--inside textarea {
    height: 100%;
    min-height: 18rem;
  }

  .mentions {
    position: absolute;
    z-index: 8;
    top: 100%;
    left: 0;
    right: 0;
    margin: 0.25rem 0 0;
    max-height: 12rem;
    overflow-y: auto;
    list-style: none;
    padding: 0.25rem;
    border: 1px solid var(--color-border-strong, #4a4a4a);
    border-radius: var(--radius-sm, 2px);
    background: var(--color-bg-raised, #1a1a1a);
    box-shadow: 0 8px 24px color-mix(in srgb, #000 45%, transparent);
  }

  .mention-field--inside .mentions {
    top: auto;
    bottom: 0.4rem;
    left: 0.4rem;
    right: 0.4rem;
    margin: 0;
  }

  .mentions__opt {
    display: flex;
    align-items: baseline;
    gap: 0.4rem;
    width: 100%;
    border: 0;
    border-radius: var(--radius-sm, 2px);
    background: transparent;
    color: var(--color-fg, #e8e8e8);
    padding: 0.3rem 0.4rem;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }

  .mentions__opt--on {
    background: color-mix(in srgb, var(--color-accent, #c9a227) 18%, transparent);
  }

  .mentions__kind {
    flex-shrink: 0;
    font-size: 0.65rem;
    text-transform: uppercase;
    letter-spacing: 0.03em;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .mentions__title {
    flex: 1 1 auto;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--text-sm, 0.875rem);
  }

  .mentions__hint {
    flex-shrink: 0;
    font-size: var(--text-xs, 0.75rem);
    color: var(--color-fg-muted, #9a9a9a);
  }
</style>
