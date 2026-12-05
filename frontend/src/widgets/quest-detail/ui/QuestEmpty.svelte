<script lang="ts">
  import EmptyState from '@/shared/ui/EmptyState.svelte'
  import QuickCards from '@/shared/ui/QuickCards.svelte'
  import type { QuestCard } from '../model/emptyCards.ts'

  /**
   * Пустая деталь журнала: надпись + карточки «Ближайшие сроки» и
   * «Недавно обновлённые» — квест открывается в один клик.
   */
  let {
    upcoming = [],
    recent = [],
    onSelect,
    onCreate,
  }: {
    upcoming?: QuestCard[]
    recent?: QuestCard[]
    onSelect?: (id: number) => void
    onCreate?: () => void
  } = $props()
</script>

<EmptyState variant="panel" title="Выберите квест слева или создайте новый" icon="target">
  {#snippet children()}
    {#if upcoming.length}
      <QuickCards label="Ближайшие сроки" items={upcoming} onSelect={(id) => onSelect?.(Number(id))} />
    {/if}
    {#if recent.length}
      <QuickCards label="Недавно обновлённые" items={recent} onSelect={(id) => onSelect?.(Number(id))} />
    {/if}
    {#if onCreate}
      <button type="button" class="btn" onclick={() => onCreate?.()}>Создать квест</button>
    {/if}
  {/snippet}
</EmptyState>
