<script lang="ts">
  import { isRaster, thumbSrc } from '@/entities/attachment'
  import type { AttachmentView } from '@/shared/api/knowledge_http.gen'
  import EventCoverLibraryModal from './EventCoverLibraryModal.svelte'

  let {
    title = '',
    eventId = 0,
    attachments = [],
    coverAttachmentId = $bindable<number | null>(null),
    coverFocus = $bindable(50),
    pendingFile = $bindable<File | null>(null),
    clearCover = $bindable(false),
  }: {
    title?: string
    eventId?: number
    attachments?: AttachmentView[]
    coverAttachmentId: number | null
    coverFocus: number
    pendingFile: File | null
    clearCover: boolean
  } = $props()

  let libraryOpen = $state(false)

  let previewUrl = $state<string | null>(null)

  $effect(() => {
    const file = pendingFile
    if (!file) {
      if (previewUrl) {
        URL.revokeObjectURL(previewUrl)
        previewUrl = null
      }
      return
    }
    const url = URL.createObjectURL(file)
    previewUrl = url
    return () => URL.revokeObjectURL(url)
  })

  const imageAttachments = $derived(attachments.filter((a) => !a.hidden && isRaster(a)))

  const activeSrc = $derived(
    previewUrl ||
      (!clearCover && coverAttachmentId ? `/api/attachments/${coverAttachmentId}/image` : null),
  )

  function onPick(e: Event) {
    const input = e.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    input.value = ''
    if (!file) return
    pendingFile = file
    clearCover = false
  }

  function pickExisting(id: number) {
    pendingFile = null
    coverAttachmentId = id
    clearCover = false
  }

  function remove() {
    pendingFile = null
    coverAttachmentId = null
    clearCover = true
  }
</script>

<div class="field">
  <div class="cover-head">
    <span class="label">Обложка афиши</span>
    <div class="cover-actions">
      <button type="button" class="btn btn--ghost cover-btn" onclick={() => (libraryOpen = true)}>
        Использовать существующую
      </button>
      <label class="btn btn--ghost cover-btn">
        {activeSrc ? 'Загрузить новую' : 'Загрузить'}
        <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden onchange={onPick} />
      </label>
      {#if activeSrc}
        <button type="button" class="btn btn--danger cover-btn" onclick={remove}>Убрать</button>
      {/if}
    </div>
  </div>
  {#if imageAttachments.length > 0}
    <div class="cover-gallery" role="listbox" aria-label="Картинки из вложений события">
      {#each imageAttachments as att (att.id)}
        <button
          type="button"
          class="cover-thumb"
          class:cover-thumb--on={!pendingFile && !clearCover && coverAttachmentId === att.id}
          title={att.filename}
          onclick={() => pickExisting(att.id)}
        >
          <img src={thumbSrc(att)} alt={att.filename} loading="lazy" />
        </button>
      {/each}
    </div>
  {/if}
  {#if activeSrc}
    <div class="cover-preview">
      <img src={activeSrc} alt="" style:object-position={`50% ${coverFocus}%`} />
      <div class="cover-preview__scrim" aria-hidden="true"></div>
      <span class="cover-preview__title">{title || 'Превью шапки'}</span>
    </div>
    <label class="cover-focus">
      <span>Высота среза ({Math.round(coverFocus)}%)</span>
      <input type="range" min="0" max="100" step="1" bind:value={coverFocus} />
    </label>
  {/if}
</div>

<EventCoverLibraryModal
  open={libraryOpen}
  currentEventId={eventId}
  selectedId={!pendingFile && !clearCover ? coverAttachmentId : null}
  onClose={() => (libraryOpen = false)}
  onSelect={(att) => pickExisting(att.id)}
/>

<style>
  .cover-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .cover-actions {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }

  .cover-btn {
    height: 1.7rem;
    padding: 0 0.55rem;
    font-size: 0.75rem;
    cursor: pointer;
  }

  .cover-gallery {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }

  .cover-thumb {
    width: 4.2rem;
    height: 2.5rem;
    padding: 0;
    border: 1.5px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 4px);
    overflow: hidden;
    background: var(--color-bg, #121212);
    cursor: pointer;
  }

  .cover-thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }

  .cover-thumb--on {
    border-color: var(--color-accent, #c9a227);
    box-shadow: 0 0 0 1px var(--color-accent, #c9a227);
  }

  .cover-preview {
    position: relative;
    width: 100%;
    height: 8.5rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    overflow: hidden;
    background: var(--color-bg, #121212);
  }

  .cover-preview img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }

  .cover-preview__scrim {
    position: absolute;
    inset: 0;
    background: linear-gradient(180deg, rgba(18, 18, 18, 0.1) 0%, rgba(18, 18, 18, 0.85) 100%);
    pointer-events: none;
  }

  .cover-preview__title {
    position: absolute;
    left: 0.65rem;
    bottom: 0.45rem;
    right: 0.65rem;
    font-family: var(--font-display, Georgia, serif);
    font-size: 0.95rem;
    color: #f4f1ea;
    text-shadow: 0 1px 6px rgba(0, 0, 0, 0.55);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    pointer-events: none;
  }

  .cover-focus {
    display: flex;
    align-items: center;
    gap: 0.65rem;
    font-size: 0.76rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .cover-focus input[type='range'] {
    flex: 1 1 auto;
    accent-color: var(--color-accent, #c9a227);
  }
</style>
