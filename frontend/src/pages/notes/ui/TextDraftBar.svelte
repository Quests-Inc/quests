<script lang="ts">
  import { caretXY } from '@/shared/lib/caretXY.ts'

  let {
    ta,
    at,
    center = false,
    onApply,
    onCancel,
    onRegen,
  }: {
    ta: HTMLTextAreaElement | null
    /** Смещение конца обрабатываемого фрагмента в показанном тексте. */
    at: number
    /** В режиме «Оба» плашка стоит по центру левого столбца. */
    center?: boolean
    onApply: () => void
    onCancel: () => void
    onRegen: () => void
  } = $props()

  let style = $state('visibility:hidden')
  let bar = $state<HTMLDivElement | null>(null)

  $effect(() => {
    const field = ta
    const pos = at
    const node = bar
    if (!field || !node) return
    const place = () => {
      const c = caretXY(field, Math.min(pos, field.value.length))
      const host = field.parentElement
      const hostW = host?.clientWidth ?? field.clientWidth
      const hostH = host?.clientHeight ?? field.clientHeight
      const width = node.offsetWidth
      const height = node.offsetHeight || 36
      if (!width) return
      if (!c) {
        style = 'left:8px;bottom:8px;top:auto'
        return
      }
      const rawLeft = center
        ? field.offsetLeft + Math.max(0, (field.clientWidth - width) / 2)
        : field.offsetLeft + c.left - field.scrollLeft
      const left = Math.max(8, Math.min(rawLeft, Math.max(8, hostW - width - 8)))
      let top = field.offsetTop + c.top - field.scrollTop + c.height + 6
      if (top + height > hostH - 4) top = Math.max(4, field.offsetTop + c.top - field.scrollTop - height - 6)
      style = `top:${top}px;left:${left}px`
    }
    place()
    const raf = requestAnimationFrame(place)
    field.addEventListener('scroll', place)
    window.addEventListener('resize', place)
    return () => {
      cancelAnimationFrame(raf)
      field.removeEventListener('scroll', place)
      window.removeEventListener('resize', place)
    }
  })
</script>

<div class="draft-bar" bind:this={bar} {style}>
  <button type="button" class="btn btn--accent" onclick={onApply}>Применить</button>
  <button type="button" class="btn" onclick={onCancel}>Отменить</button>
  <button type="button" class="btn" onclick={onRegen}>Перегенерировать</button>
</div>

<style>
  .draft-bar {
    position: absolute;
    z-index: 8;
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 0.25rem;
    width: max-content;
    max-width: calc(100% - 16px);
    padding: 0.2rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-lg, 12px);
    background: var(--color-bg-raised, #1a1a1a);
    box-shadow: 0 6px 16px color-mix(in srgb, #000 35%, transparent);
  }

  .draft-bar :global(.btn) {
    height: 1.7rem;
    padding: 0 0.4rem;
    font-size: 0.72rem;
    white-space: nowrap;
  }
</style>
