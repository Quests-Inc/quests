<script lang="ts">
  import { untrack } from 'svelte'
  import { updateQuest } from '@/shared/api/client.ts'
  import { partsToSeconds, secondsToParts } from '@/shared/lib/duration.ts'
  import EventOffsetFields from '@/shared/ui/EventOffsetFields.svelte'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'

  type LinkedQuest = {
    id: number
    title?: string
    event_id?: number | null
    event_edge?: string
    event_dir?: string
    event_offset_seconds?: number | null
  }

  let {
    open = false,
    eventId = 0,
    quest = null,
    onClose,
    onSaved,
  }: {
    open: boolean
    eventId: number
    quest: LinkedQuest | null
    onClose: () => void
    onSaved: () => void
  } = $props()

  let dir = $state<'before' | 'after'>('before')
  let edge = $state<'start' | 'end'>('start')
  let hours = $state('')
  let minutes = $state('')
  let saving = $state(false)
  let formError = $state('')

  $effect(() => {
    if (!open || !quest) return
    const q = quest
    untrack(() => {
      formError = ''
      dir = q.event_dir === 'after' ? 'after' : 'before'
      edge = q.event_edge === 'end' ? 'end' : 'start'
      ;({ hours, minutes } = secondsToParts(q.event_offset_seconds))
    })
  })

  async function onSubmit(e: SubmitEvent) {
    e.preventDefault()
    if (!quest?.id || !eventId || saving) return
    saving = true
    formError = ''
    try {
      await updateQuest(quest.id, {
        event_id: eventId,
        event_edge: edge,
        event_dir: dir,
        event_offset_seconds: partsToSeconds(hours, minutes) ?? 0,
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

<ModalShell {open} {onClose} labelledby="event-offset-title" zIndex={60} closeDisabled={saving}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead
      id="event-offset-title"
      title={quest?.title ? `Срок: ${quest.title}` : 'Срок относительно события'}
      icon="calendar"
      {onClose}
      closeDisabled={saving}
    />
    {#if formError}
      <p class="form-error" role="alert">{formError}</p>
    {/if}
    <EventOffsetFields bind:dir bind:edge bind:hours bind:minutes />
    <ModalFoot
      onCancel={onClose}
      submitLabel="Сохранить"
      submitIcon="save"
      busy={saving}
    />
  </form>
</ModalShell>
