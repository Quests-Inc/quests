<script lang="ts">
  import { untrack } from 'svelte'
  import { isRaster, thumbSrc } from '@/entities/attachment'
  import { listAllAttachments } from '@/shared/api/client.ts'
  import type { AttachmentView } from '@/shared/api/knowledge_http.gen'
  import { parseApiDate } from '@/shared/lib/time.ts'
  import Icon from '@/shared/ui/Icon.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'

  type SourceFilter = 'all' | 'event' | 'note' | 'quest' | 'questline'
  type SortMode = 'events' | 'newest' | 'name'

  let {
    open = false,
    currentEventId = 0,
    selectedId = null,
    zIndex = 70,
    onClose,
    onSelect,
  }: {
    open: boolean
    currentEventId?: number
    selectedId?: number | null
    zIndex?: number
    onClose: () => void
    onSelect: (att: AttachmentView) => void
  } = $props()

  let loading = $state(false)
  let error = $state('')
  let allImages = $state<AttachmentView[]>([])
  let query = $state('')
  let sourceFilter = $state<SourceFilter>('all')
  let sortMode = $state<SortMode>('events')

  const SOURCE_OPTIONS: { id: SourceFilter; label: string }[] = [
    { id: 'all', label: 'Все' },
    { id: 'event', label: 'События' },
    { id: 'note', label: 'Заметки' },
    { id: 'quest', label: 'Квесты' },
    { id: 'questline', label: 'Линии' },
  ]

  const SORT_OPTIONS: { id: SortMode; label: string }[] = [
    { id: 'events', label: 'Сначала события' },
    { id: 'newest', label: 'Сначала новые' },
    { id: 'name', label: 'По имени' },
  ]

  function ownerLabel(att: AttachmentView): string {
    if (att.owner_type === 'event' && currentEventId && att.owner_id === currentEventId) {
      return 'это событие'
    }
    if (att.owner_type === 'workspace') return 'пространство'
    return `${att.owner_type}=${att.owner_id}`
  }

  function uploadedMs(att: AttachmentView): number {
    return parseApiDate(att.uploaded_at)?.getTime() ?? 0
  }

  function loadImages() {
    loading = true
    error = ''
    void listAllAttachments({ stat: false })
      .then((groups) => {
        const flat: AttachmentView[] = []
        if (groups && typeof groups === 'object') {
          for (const byOwner of Object.values(groups)) {
            if (!byOwner || typeof byOwner !== 'object') continue
            for (const list of Object.values(byOwner)) {
              if (!Array.isArray(list)) continue
              for (const att of list) {
                if (att && !att.hidden && isRaster(att)) {
                  flat.push(att)
                }
              }
            }
          }
        }
        allImages = flat
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : 'Не удалось загрузить вложения'
        allImages = []
      })
      .finally(() => {
        loading = false
      })
  }

  $effect(() => {
    if (!open) return
    untrack(() => {
      query = ''
      sourceFilter = 'all'
      sortMode = 'events'
      loadImages()
    })
  })

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase()
    const rows = allImages.filter((att) => {
      if (sourceFilter !== 'all' && att.owner_type !== sourceFilter) return false
      if (!q) return true
      const ref = `${att.owner_type}=${att.owner_id}`.toLowerCase()
      return (
        att.filename.toLowerCase().includes(q) ||
        (att.comment || '').toLowerCase().includes(q) ||
        ref.includes(q) ||
        `#${att.id}`.includes(q) ||
        String(att.id) === q
      )
    })

    return rows.sort((a, b) => {
      if (sortMode === 'name') {
        return a.filename.localeCompare(b.filename, 'ru') || b.id - a.id
      }
      if (sortMode === 'newest') {
        return uploadedMs(b) - uploadedMs(a) || b.id - a.id
      }
      // 'events': current event's own images first, then other events, then everything else; newest first inside each group.
      const rank = (att: AttachmentView) => {
        if (att.owner_type === 'event' && currentEventId && att.owner_id === currentEventId) return 0
        if (att.owner_type === 'event') return 1
        return 2
      }
      return rank(a) - rank(b) || uploadedMs(b) - uploadedMs(a) || b.id - a.id
    })
  })

  function pick(att: AttachmentView) {
    onSelect(att)
    onClose()
  }
</script>

<ModalShell {open} {onClose} labelledby="cover-library-title" {zIndex} maxWidth="48rem">
  <div class="cover-lib">
    <ModalHead id="cover-library-title" title="Выбрать существующую картинку" icon="image-open" {onClose} />

    <div class="cover-lib__toolbar">
      <div class="cover-lib__search">
        <Icon name="search" size={14} />
        <input
          type="search"
          bind:value={query}
          placeholder="Поиск по имени файла, event=4 или id…"
          aria-label="Поиск картинок"
        />
      </div>
      <div class="cover-lib__controls">
        <div class="cover-lib__pills" role="group" aria-label="Источник">
          {#each SOURCE_OPTIONS as opt (opt.id)}
            <button
              type="button"
              class="cover-lib__pill"
              class:cover-lib__pill--on={sourceFilter === opt.id}
              onclick={() => (sourceFilter = opt.id)}
            >
              {opt.label}
            </button>
          {/each}
        </div>
        <div class="cover-lib__pills" role="group" aria-label="Сортировка">
          {#each SORT_OPTIONS as opt (opt.id)}
            <button
              type="button"
              class="cover-lib__pill"
              class:cover-lib__pill--on={sortMode === opt.id}
              onclick={() => (sortMode = opt.id)}
            >
              {opt.label}
            </button>
          {/each}
        </div>
      </div>
    </div>

    {#if loading}
      <p class="cover-lib__state">Загружаем картинки…</p>
    {:else if error}
      <p class="form-error" role="alert">{error}</p>
    {:else if filtered.length === 0}
      <p class="cover-lib__state">Подходящих картинок нет.</p>
    {:else}
      <div class="cover-lib__grid" role="listbox" aria-label="Существующие картинки">
        {#each filtered as att (att.id)}
          <button
            type="button"
            class="cover-lib__card"
            class:cover-lib__card--on={selectedId === att.id}
            role="option"
            aria-selected={selectedId === att.id}
            onclick={() => pick(att)}
            title={`${att.filename} (${ownerLabel(att)})`}
          >
            <span class="cover-lib__thumb">
              <img src={thumbSrc(att)} alt={att.filename} loading="lazy" />
              {#if att.owner_type === 'event' && currentEventId && att.owner_id === currentEventId}
                <span class="cover-lib__badge cover-lib__badge--self">текущее</span>
              {/if}
            </span>
            <span class="cover-lib__meta">
              <span class="cover-lib__name">{att.filename}</span>
              <span class="cover-lib__owner mono">{ownerLabel(att)}</span>
            </span>
          </button>
        {/each}
      </div>
    {/if}
  </div>
</ModalShell>

<style>
  .cover-lib {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 1rem 1.15rem 1.15rem;
  }

  .cover-lib__toolbar {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .cover-lib__search {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    padding: 0 0.65rem;
    height: 2.1rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg, #121212);
    color: var(--color-fg-subtle, #888);
  }

  .cover-lib__search:focus-within {
    border-color: var(--color-accent, #c9a227);
  }

  .cover-lib__search input {
    flex: 1 1 auto;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--color-fg, #e8e8e8);
    font: inherit;
    font-size: 0.85rem;
    outline: none;
  }

  .cover-lib__controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.4rem 0.75rem;
  }

  .cover-lib__pills {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem;
  }

  .cover-lib__pill {
    height: 1.65rem;
    padding: 0 0.5rem;
    border: 1px solid var(--color-border, #333);
    border-radius: 999px;
    background: transparent;
    color: var(--color-fg-muted, #9a9a9a);
    font: inherit;
    font-size: 0.73rem;
    cursor: pointer;
    white-space: nowrap;
  }

  .cover-lib__pill:hover:not(.cover-lib__pill--on) {
    color: var(--color-fg, #e8e8e8);
    border-color: var(--color-border-strong, #4a4a4a);
  }

  .cover-lib__pill--on {
    border-color: var(--color-accent, #c9a227);
    color: var(--color-accent, #c9a227);
    background: color-mix(in srgb, var(--color-accent, #c9a227) 14%, transparent);
  }

  .cover-lib__state {
    margin: 1rem 0;
    text-align: center;
    font-size: 0.85rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .cover-lib__grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    grid-auto-rows: max-content;
    align-content: start;
    gap: 0.6rem;
    max-height: 55vh;
    overflow-y: auto;
    padding: 0.1rem;
  }

  .cover-lib__card {
    display: flex;
    flex-direction: column;
    padding: 0;
    border: 1.5px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg, #121212);
    overflow: hidden;
    text-align: left;
    cursor: pointer;
    transition: border-color 0.12s ease;
  }

  .cover-lib__card:hover {
    border-color: var(--color-border-strong, #555);
  }

  .cover-lib__card--on {
    border-color: var(--color-accent, #c9a227);
    box-shadow: 0 0 0 1px var(--color-accent, #c9a227);
  }

  .cover-lib__thumb {
    position: relative;
    display: block;
    flex-shrink: 0;
    width: 100%;
    aspect-ratio: 16 / 9;
    background: var(--color-bg-muted, #1c1c1c);
    overflow: hidden;
  }

  .cover-lib__thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }

  .cover-lib__badge {
    position: absolute;
    top: 0.3rem;
    left: 0.3rem;
    padding: 0.1rem 0.35rem;
    border-radius: 4px;
    font-size: 0.65rem;
    background: rgba(18, 18, 18, 0.82);
    color: var(--color-fg, #e8e8e8);
    border: 1px solid rgba(255, 255, 255, 0.15);
  }

  .cover-lib__badge--self {
    color: var(--color-accent, #c9a227);
    border-color: color-mix(in srgb, var(--color-accent, #c9a227) 60%, transparent);
  }

  .cover-lib__meta {
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    gap: 0.1rem;
    padding: 0.35rem 0.45rem 0.4rem;
    min-width: 0;
  }

  .cover-lib__name {
    font-size: 0.76rem;
    color: var(--color-fg, #e8e8e8);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cover-lib__owner {
    font-size: 0.68rem;
    color: var(--color-fg-subtle, #888);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  @media (max-width: 640px) {
    .cover-lib__grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
