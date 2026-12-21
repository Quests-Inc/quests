<script lang="ts">
  import { untrack } from 'svelte'
  import { updateQuest } from '@/shared/api/client.ts'
  import { partsToSeconds } from '@/shared/lib/duration.ts'
  import EventOffsetFields from '@/shared/ui/EventOffsetFields.svelte'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import Picker from '@/shared/ui/Picker.svelte'

  type QuestOption = {
    id: number
    title?: string
    status?: string
    event_id?: number | null
  }

  let {
    open = false,
    eventId = 0,
    quests = [],
    onClose,
    onSaved,
  }: {
    open: boolean
    eventId: number
    quests: QuestOption[]
    onClose: () => void
    onSaved: () => void
  } = $props()

  let questId = $state('')
  let dir = $state<'before' | 'after'>('before')
  let edge = $state<'start' | 'end'>('start')
  let hours = $state('')
  let minutes = $state('')
  let saving = $state(false)
  let formError = $state('')

  const availableOptions = $derived(
    quests
      .filter((q) => q.event_id !== eventId && q.status !== 'archived')
      .map((q) => ({ id: String(q.id), label: q.title || `Квест #${q.id}` })),
  )

  $effect(() => {
    if (!open) return
    untrack(() => {
      formError = ''
      questId = ''
      dir = 'before'
      edge = 'start'
      hours = ''
      minutes = ''
    })
  })

  async function onSubmit(e: SubmitEvent) {
    e.preventDefault()
    if (!eventId || saving) return
    if (!questId) {
      formError = 'Выберите квест'
      return
    }
    saving = true
    formError = ''
    try {
      await updateQuest(Number(questId), {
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

<ModalShell {open} {onClose} labelledby="event-link-title" zIndex={60} closeDisabled={saving}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead id="event-link-title" title="Привязать квест" icon="link" {onClose} closeDisabled={saving} />
    {#if formError}
      <p class="form-error" role="alert">{formError}</p>
    {/if}
    <div class="field">
      <span class="label">Квест</span>
      <Picker
        options={availableOptions}
        bind:value={questId}
        noneLabel="выберите квест"
        label="Квест"
        showDot={false}
      />
    </div>
    <div class="field">
      <span class="label">Срок относительно события</span>
      <EventOffsetFields bind:dir bind:edge bind:hours bind:minutes />
    </div>
    <ModalFoot onCancel={onClose} submitLabel="Привязать" submitIcon="checkmark" busy={saving} disabled={!questId} />
  </form>
</ModalShell>
