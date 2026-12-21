<script lang="ts">
  import { untrack } from 'svelte'
  import { ColorIconPicker } from '@/entities/questline'
  import { clearEventIcon, updateEvent, uploadEventIcon } from '@/shared/api/client.ts'
  import type { EventRead } from '@/shared/api/journal.gen'
  import { EVENT_COLOR, EVENT_ICONS } from '@/shared/lib/event.ts'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'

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

  let color = $state(EVENT_COLOR)
  let icon = $state('calendar')
  let pendingFile = $state<File | null>(null)
  let clearCustom = $state(false)
  let saving = $state(false)
  let formError = $state('')

  $effect(() => {
    if (!open || !event) return
    const ev = event
    untrack(() => {
      formError = ''
      color = ev.color || EVENT_COLOR
      icon = ev.icon || 'calendar'
      pendingFile = null
      clearCustom = false
    })
  })

  async function onSubmit(e: SubmitEvent) {
    e.preventDefault()
    if (!event?.id || saving) return
    saving = true
    formError = ''
    try {
      await updateEvent(event.id, { color, icon })
      if (pendingFile) {
        await uploadEventIcon(event.id, pendingFile)
      } else if (clearCustom && event.icon_url) {
        await clearEventIcon(event.id)
      }
      onSaved()
      onClose()
    } catch (err) {
      formError = err instanceof Error ? err.message : 'Не сохранилось'
    } finally {
      saving = false
    }
  }
</script>

<ModalShell {open} {onClose} labelledby="event-icon-title" zIndex={60} closeDisabled={saving}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead id="event-icon-title" title="Цвет и иконка" icon="calendar" {onClose} closeDisabled={saving} />
    {#if formError}
      <p class="form-error" role="alert">{formError}</p>
    {/if}
    <ColorIconPicker
      bind:color
      bind:icon
      iconUrl={event?.icon_url || null}
      bind:pendingFile
      bind:clearCustom
      icons={EVENT_ICONS}
      ownerLabel="этого события"
    />
    <ModalFoot onCancel={onClose} submitLabel="Сохранить" submitIcon="save" busy={saving} />
  </form>
</ModalShell>
