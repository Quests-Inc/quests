<script lang="ts">
  import { tick } from 'svelte'
  import { commitQuestTitle } from '@/features/inline-prose'
  import RefText from '@/shared/ui/RefText.svelte'

  let { quest, title, labels = {}, onRef, typing = false, onContextMenu }: {
    quest: { id: number; title: string; status: string }
    title: string
    labels?: Record<string, string>
    onRef?: (kind: string, id: number) => void
    typing?: boolean
    onContextMenu?: (event: MouseEvent) => void
  } = $props()
  let editing = $state(false)
  let draft = $state('')
  let error = $state('')
  let busy = $state(false)
  let input = $state<HTMLTextAreaElement | null>(null)

  async function start(event: MouseEvent) {
    if (busy || (event.target instanceof Element && event.target.closest('a'))) return
    draft = quest.title
    error = ''
    editing = true
    await tick()
    input?.focus()
    input?.select()
  }
  async function commit() {
    if (!editing || busy) return
    const next = draft.trim()
    if (!next) {
      error = 'Введите название'
      input?.focus()
      return
    }
    if (next === quest.title) { editing = false; return }
    busy = true
    try {
      await commitQuestTitle(quest.id, next)
      editing = false
      error = ''
    } catch (e) {
      error = (e as Error).message || 'Не удалось сохранить название'
    } finally { busy = false }
  }
  function keydown(event: KeyboardEvent) {
    if (event.key === 'Enter') {
      event.preventDefault()
      event.stopPropagation()
      void commit()
    } else if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      if (!busy) { editing = false; error = '' }
    }
  }
</script>

<div class="quest-title">
  {#if editing}
    <textarea class="detail__title quest-title__input" aria-label="Название квеста" rows="2" bind:this={input} bind:value={draft} readonly={busy} onblur={commit} onkeydown={keydown} title="Enter — сохранить, Esc — отмена"></textarea>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <h2 class="detail__title" title="Двойной клик — переименовать" ondblclick={start} oncontextmenu={onContextMenu}>
      <span class="strike" class:strike--done={quest.status === 'completed'}><RefText source={title} {labels} {onRef} {typing} /></span>
    </h2>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
</div>

<style>
  .quest-title { flex: 1; min-width: 0; }
  .quest-title__input { width: 100%; box-sizing: border-box; resize: vertical; background: transparent; field-sizing: content; }
  [role='alert'] { color: var(--color-danger, #e57373); margin: .25rem 0 0; }
</style>
