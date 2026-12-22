<script lang="ts">
  import { untrack } from 'svelte'
  import {
    listAttachments,
    updateEvent,
    uploadAttachment,
  } from '@/shared/api/client.ts'
  import type { AttachmentView } from '@/shared/api/knowledge_http.gen'
  import type { EventRead } from '@/shared/api/journal.gen'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import EventCoverFields from './EventCoverFields.svelte'

  let {
    open = false,
    event = null,
    onClose,
    onSaved,
  }: {
    open: boolean
    event: EventRead | null
    onClose: () => void
    onSaved: () => void
  } = $props()

  let attachments = $state<AttachmentView[]>([])
  let coverAttachmentId = $state<number | null>(null)
  let coverFocus = $state(50)
  let pendingFile = $state<File | null>(null)
  let clearCover = $state(false)
  let saving = $state(false)
  let formError = $state('')

  $effect(() => {
    if (!open || !event) return
    const ev = event
    untrack(() => {
      formError = ''
      pendingFile = null
      clearCover = false
      coverAttachmentId = ev.cover_attachment_id ?? null
      coverFocus = typeof ev.cover_focus === 'number' ? ev.cover_focus : 50
      void listAttachments('event', ev.id, { stat: false })
        .then((rows) => {
          attachments = Array.isArray(rows) ? rows : []
        })
        .catch(() => {
          attachments = []
        })
    })
  })

  async function onSubmit(e: SubmitEvent) {
    e.preventDefault()
    if (!event?.id || saving) return
    saving = true
    formError = ''
    try {
      let nextCoverId = clearCover ? null : coverAttachmentId
      if (pendingFile) {
        const uploaded = await uploadAttachment('event', event.id, pendingFile)
        nextCoverId = uploaded.id
      }
      await updateEvent(event.id, {
        cover_attachment_id: nextCoverId,
        cover_focus: Math.round(coverFocus),
      })
      onSaved()
      onClose()
    } catch (err) {
      formError = err instanceof Error ? err.message : 'Не сохранилось'
    } finally {
      saving = false
    }
  }
</script>

<ModalShell {open} {onClose} labelledby="event-cover-title" zIndex={60} maxWidth="36rem" closeDisabled={saving}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead id="event-cover-title" title="Обложка афиши" icon="calendar" {onClose} closeDisabled={saving} />
    {#if formError}
      <p class="form-error" role="alert">{formError}</p>
    {/if}
    <EventCoverFields
      title={event?.title || ''}
      eventId={event?.id ?? 0}
      {attachments}
      bind:coverAttachmentId
      bind:coverFocus
      bind:pendingFile
      bind:clearCover
    />
    <ModalFoot onCancel={onClose} submitLabel="Сохранить" submitIcon="save" busy={saving} />
  </form>
</ModalShell>
