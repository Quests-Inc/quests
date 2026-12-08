<script lang="ts">
  import { ago } from '@/shared/lib/time.ts'
  import EmptyState from '@/shared/ui/EmptyState.svelte'
  import QuickCards from '@/shared/ui/QuickCards.svelte'

  /**
   * Пустой канвас заметок: надпись + карточки «недавние» (MRU первым,
   * добитые до 8 по updated_at) — рабочая заметка открывается в один клик.
   */
  let {
    notes = [],
    recentIds = [],
    onSelectNote,
    onCreateNote,
  }: {
    notes?: { id: number; title?: string; color?: string; icon?: string; icon_url?: string; updated_at?: string }[]
    recentIds?: number[]
    onSelectNote?: (id: number) => void
    onCreateNote?: () => void
  } = $props()

  const quickItems = $derived.by(() => {
    const byId = new Map(notes.map((n) => [n.id, n]))
    const ids = [...new Set(recentIds.filter((id) => byId.has(id)))]
    const byUpdated = [...notes].sort((a, b) => (b.updated_at ?? '').localeCompare(a.updated_at ?? ''))
    for (const n of byUpdated) {
      if (ids.length >= 8) break
      if (!ids.includes(n.id)) ids.push(n.id)
    }
    return ids.map((id) => {
      const n = byId.get(id)!
      return {
        id,
        title: n.title || `Заметка ${id}`,
        icon: n.icon,
        iconUrl: n.icon_url,
        color: n.color,
        meta: ago(n.updated_at),
      }
    })
  })
  const quickLabel = $derived(recentIds.length ? 'Недавно открытые' : 'Недавно обновлённые')
</script>

<EmptyState icon="document">
  {#snippet heading()}
    Выберите заметку или {#if onCreateNote}<button type="button" class="es-link" onclick={() => onCreateNote()}>создайте новую</button>{:else}создайте новую{/if}
  {/snippet}
  {#snippet children()}
    {#if quickItems.length}
      <QuickCards items={quickItems} label={quickLabel} onSelect={(id) => onSelectNote?.(Number(id))} />
    {/if}
  {/snippet}
</EmptyState>
