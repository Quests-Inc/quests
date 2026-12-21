<script lang="ts">
  import { untrack } from 'svelte'
  import { updateEvent } from '@/shared/api/client.ts'
  import type { EventRead } from '@/shared/api/journal.gen'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import { eventBoundsIso, inclusiveEndDate, isoParts } from '../model/eventBounds.ts'
  import EventWhenFields from './EventWhenFields.svelte'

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

  let allDay = $state(true)
  let startDate = $state('')
  let startHour = $state('12')
  let startMinute = $state('00')
  let endDate = $state('')
  let endHour = $state('13')
  let endMinute = $state('00')
  let rangeError = $state('')
  let saving = $state(false)
  let formError = $state('')

  $effect(() => {
    if (!open || !event) return
    const ev = event
    untrack(() => {
      formError = ''
      const isAllDay = Boolean(ev.all_day)
      allDay = isAllDay
      const s = isoParts(ev.starts_at)
      startDate = s.date
      startHour = s.hour
      startMinute = s.minute
      if (isAllDay) {
        endDate = inclusiveEndDate(ev.ends_at) || s.date
        endHour = '00'
        endMinute = '00'
      } else {
        const e = isoParts(ev.ends_at)
        endDate = e.date
        endHour = e.hour
        endMinute = e.minute
      }
    })
  })

  async function onSubmit(e: SubmitEvent) {
    e.preventDefault()
    if (!event?.id || saving) return
    if (!startDate || !endDate) {
      formError = 'Нужны начало и конец'
      return
    }
    if (rangeError) {
      formError = rangeError
      return
    }
    const { start, end } = eventBoundsIso(allDay, startDate, startHour, startMinute, endDate, endHour, endMinute)
    if (!start || !end) {
      formError = 'Не разобрать время'
      return
    }
    saving = true
    formError = ''
    try {
      await updateEvent(event.id, { starts_at: start, ends_at: end, all_day: allDay })
      onSaved()
      onClose()
    } catch (err) {
      formError = err instanceof Error ? err.message : 'Не сохранилось'
    } finally {
      saving = false
    }
  }
</script>

<ModalShell {open} {onClose} labelledby="event-when-title" zIndex={60} closeDisabled={saving}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead id="event-when-title" title="Время события" icon="calendar" {onClose} closeDisabled={saving} />
    {#if formError}
      <p class="form-error" role="alert">{formError}</p>
    {/if}
    <EventWhenFields
      active={open}
      bind:allDay
      bind:startDate
      bind:startHour
      bind:startMinute
      bind:endDate
      bind:endHour
      bind:endMinute
      bind:rangeError
    />
    <ModalFoot onCancel={onClose} submitLabel="Сохранить" submitIcon="save" busy={saving} disabled={Boolean(rangeError)} />
  </form>
</ModalShell>
