<script lang="ts">
  import { untrack } from 'svelte'
  import {
    clearEventIcon,
    createEvent,
    deleteEvent,
    updateEvent,
    uploadEventIcon,
  } from '@/shared/api/client.ts'
  import { EVENT_COLOR, EVENT_ICONS, eventPhrase } from '@/shared/lib/event.ts'
  import { ColorIconPicker } from '@/entities/questline'
  import { localInputToUtcIso, parseApiDate, toLocalInputValue } from '@/shared/lib/time.ts'
  import type { EventRead } from '@/shared/api/journal.gen'
  import ConfirmModal from '@/shared/ui/ConfirmModal.svelte'
  import DateInput from '@/shared/ui/DateInput.svelte'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import TimeSelect from '@/shared/ui/TimeSelect.svelte'
  import EventOffsetModal from './EventOffsetModal.svelte'

  let {
    open = false,
    event = null,
    dayKey = '',
    labels = {},
    onClose,
    onSaved,
    quests = [],
    onOpenQuest,
    onRef,
  }: {
    open: boolean
    event?: EventRead | null
    dayKey?: string
    labels?: Record<string, string>
    onClose: () => void
    onSaved: () => void
    quests?: {
      id: number
      title?: string
      event_id?: number | null
      event_edge?: string
      event_dir?: string
      event_offset_seconds?: number | null
      event_title?: string | null
    }[]
    onOpenQuest?: (id: number) => void
    onRef?: (kind: string, id: number) => void
  } = $props()

  let title = $state('')
  let description = $state('')
  let color = $state(EVENT_COLOR)
  let icon = $state('calendar')
  let iconUrl = $state((null as string | null))
  let pendingFile = $state((null as File | null))
  let clearCustom = $state(false)
  let allDay = $state(true)
  let startDate = $state('')
  let startHour = $state('00')
  let startMinute = $state('00')
  let endDate = $state('')
  let endHour = $state('00')
  let endMinute = $state('00')
  let saving = $state(false)
  let deleting = $state(false)
  let deleteOpen = $state(false)
  let offsetQuest = $state<NonNullable<typeof quests>[number] | null>(null)
  let formError = $state('')

  function pad(n: number) {
    return String(n).padStart(2, '0')
  }

  function todayDateStr() {
    const d = new Date()
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  }

  function pluralQuests(n: number) {
    const mod10 = n % 10
    const mod100 = n % 100
    if (mod10 === 1 && mod100 !== 11) return `${n} квест`
    if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${n} квеста`
    return `${n} квестов`
  }

  function parts(iso: string | undefined) {
    const local = toLocalInputValue(iso)
    if (!local.includes('T')) return { date: '', hour: '00', minute: '00' }
    const [date, t] = local.split('T')
    const [hour = '00', minute = '00'] = (t || '').slice(0, 5).split(':')
    return { date, hour, minute }
  }

  /** Inclusive last day of an all-day interval stored as [start, next midnight). */
  function inclusiveEndDate(iso: string) {
    const d = parseApiDate(iso)
    if (!d) return ''
    if (d.getHours() === 0 && d.getMinutes() === 0) d.setDate(d.getDate() - 1)
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  }

  $effect(() => {
    if (!open) return
    const ev = event
    const key = dayKey
    untrack(() => {
      formError = ''
      pendingFile = null
      clearCustom = false
      if (ev?.id) {
        const isAllDay = Boolean(ev.all_day)
        title = ev.title
        description = ev.description || ''
        color = ev.color || EVENT_COLOR
        icon = ev.icon || 'calendar'
        iconUrl = ev.icon_url || null
        allDay = isAllDay
        const start = parts(ev.starts_at)
        startDate = start.date
        startHour = start.hour
        startMinute = start.minute
        if (isAllDay) {
          endDate = inclusiveEndDate(ev.ends_at) || start.date
          endHour = '00'
          endMinute = '00'
        } else {
          const end = parts(ev.ends_at)
          endDate = end.date
          endHour = end.hour
          endMinute = end.minute
        }
        return
      }
      const fallbackDay = key || todayDateStr()
      title = ''
      description = ''
      color = EVENT_COLOR
      icon = 'calendar'
      iconUrl = null
      allDay = true
      startDate = fallbackDay
      endDate = fallbackDay
      startHour = '12'
      startMinute = '00'
      endHour = '13'
      endMinute = '00'
    })
  })

  // Auto-advance endDate when user picks a startDate after endDate (or endDate is empty).
  $effect(() => {
    const isOpen = open
    const s = startDate
    if (!isOpen || !s) return
    untrack(() => {
      if (!endDate || endDate < s) {
        endDate = s
      }
    })
  })

  const linkedQuests = $derived(event?.id ? quests.filter((q) => q.event_id === event.id) : [])

  const rangeError = $derived.by(() => {
    if (!startDate || !endDate) return ''
    if (endDate < startDate) return 'Конец не может быть раньше начала'
    if (!allDay && endDate === startDate) {
      const s = Number(startHour) * 60 + Number(startMinute)
      const e = Number(endHour) * 60 + Number(endMinute)
      if (e < s) return 'Время конца не может быть раньше времени начала'
    }
    return ''
  })

  function bounds() {
    if (allDay) {
      const start = localInputToUtcIso(`${startDate}T00:00`)
      const endDay = new Date(`${endDate}T00:00`)
      endDay.setDate(endDay.getDate() + 1)
      const end = localInputToUtcIso(
        `${endDay.getFullYear()}-${pad(endDay.getMonth() + 1)}-${pad(endDay.getDate())}T00:00`,
      )
      return { start, end }
    }
    return {
      start: localInputToUtcIso(`${startDate}T${startHour}:${startMinute}`),
      end: localInputToUtcIso(`${endDate}T${endHour}:${endMinute}`),
    }
  }

  async function onSubmit(submit: { preventDefault: () => void }) {
    submit.preventDefault()
    if (!title.trim()) {
      formError = 'Нужно название'
      return
    }
    if (!startDate || !endDate) {
      formError = 'Нужны начало и конец'
      return
    }
    if (rangeError) {
      formError = rangeError
      return
    }
    const { start, end } = bounds()
    if (!start || !end) {
      formError = 'Не разобрать время'
      return
    }
    saving = true
    formError = ''
    try {
      const payload = {
        title: title.trim(),
        description: description.trim(),
        starts_at: start,
        ends_at: end,
        all_day: allDay,
        color,
        icon,
      }
      let saved = event?.id ? await updateEvent(event.id, payload) : await createEvent(payload)
      if (pendingFile && saved?.id) {
        saved = await uploadEventIcon(saved.id, pendingFile)
      } else if (clearCustom && event?.id && iconUrl) {
        saved = await clearEventIcon(event.id)
      }
      void saved
      onSaved()
      onClose()
    } catch (err) {
      formError = err instanceof Error ? err.message : 'Не сохранилось'
    } finally {
      saving = false
    }
  }

  async function confirmDelete() {
    if (!event?.id) return
    deleting = true
    try {
      await deleteEvent(event.id)
      deleteOpen = false
      onSaved()
      onClose()
    } catch (err) {
      formError = err instanceof Error ? err.message : 'Не удалилось'
      deleteOpen = false
    } finally {
      deleting = false
    }
  }
</script>

<ModalShell {open} onClose={onClose} labelledby="event-title" closeDisabled={saving || deleting}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead id="event-title" title={event?.id ? 'Событие' : 'Новое событие'} icon="calendar" onClose={onClose} closeDisabled={saving || deleting} />
    {#if formError}
      <p class="form-error" role="alert">{formError}</p>
    {/if}
    <label class="field">
      <span class="label">Название</span>
      <input type="text" bind:value={title} required />
    </label>
    <label class="field">
      <span class="label">Описание</span>
      <textarea rows="3" bind:value={description}></textarea>
    </label>
    <ColorIconPicker
      bind:color
      bind:icon
      {iconUrl}
      bind:pendingFile
      bind:clearCustom
      icons={EVENT_ICONS}
      ownerLabel="этого события"
    />
    {#if event?.id && linkedQuests.length}
      <div class="field">
        <span class="label">Привязанные квесты ({linkedQuests.length})</span>
        <ul class="event-quests">
          {#each linkedQuests as q (q.id)}
            <li class="event-quests__row">
              <button type="button" class="event-quests__quest" onclick={() => onOpenQuest?.(q.id)}>{q.title}</button>
              <button
                type="button"
                class="event-quests__phrase"
                onclick={() => (offsetQuest = q)}
                title="Изменить срок относительно события"
              >
                {eventPhrase({ ...q, event_id: event.id }, { omitTitle: true })}
              </button>
            </li>
          {/each}
        </ul>
      </div>
    {/if}
    <label class="check">
      <input type="checkbox" bind:checked={allDay} />
      Весь день
    </label>
    <div class="field-row">
      <div class="field">
        <span class="label">Начало</span>
        <div class="event-when">
          <DateInput bind:value={startDate} label="Начало" />
          {#if !allDay}
            <TimeSelect bind:hour={startHour} bind:minute={startMinute} label="Время начала" />
          {/if}
        </div>
      </div>
      <div class="field">
        <span class="label">Конец</span>
        <div class="event-when">
          <DateInput bind:value={endDate} label="Конец" />
          {#if !allDay}
            <TimeSelect bind:hour={endHour} bind:minute={endMinute} label="Время конца" />
          {/if}
        </div>
      </div>
    </div>
    {#if rangeError}
      <p class="form-error" role="alert">{rangeError}</p>
    {/if}
    <ModalFoot
      onCancel={onClose}
      submitLabel={event?.id ? 'Сохранить' : 'Создать'}
      submitIcon={event?.id ? 'save' : 'checkmark'}
      busy={saving}
      disabled={deleting || Boolean(rangeError)}
    >
      {#snippet left()}
        {#if event?.id}
          <button type="button" class="btn btn--danger" onclick={() => (deleteOpen = true)} disabled={saving || deleting}>
            Удалить
          </button>
        {/if}
      {/snippet}
    </ModalFoot>
  </form>
</ModalShell>

<ConfirmModal
  open={deleteOpen}
  title="Удалить событие?"
  message={title
    ? linkedQuests.length
      ? `Удалить «${title}»? ${pluralQuests(linkedQuests.length)} останутся с уже вычисленным сроком.`
      : `Удалить «${title}»?`
    : ''}
  busy={deleting}
  onCancel={() => {
    if (!deleting) deleteOpen = false
  }}
  onConfirm={confirmDelete}
/>

<EventOffsetModal
  open={Boolean(offsetQuest)}
  eventId={event?.id ?? 0}
  quest={offsetQuest}
  onClose={() => (offsetQuest = null)}
  onSaved={() => {
    onSaved()
  }}
/>

<style>
  .event-when {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .event-when :global(.date-input) {
    flex: 1 1 auto;
    min-width: 0;
  }

  .event-when :global(.date-input__btn) {
    width: 100%;
    text-align: start;
  }

  .event-quests {
    display: grid;
    margin: 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg, #121212);
    overflow: hidden;
  }

  .event-quests__row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 0.25rem 0.75rem;
    padding: 0.45rem 0.65rem;
    border-top: 1px solid var(--color-border, #333);
  }

  .event-quests__row:first-child {
    border-top: 0;
  }

  .event-quests__quest {
    padding: 0;
    border: 0;
    background: none;
    color: var(--color-fg, #e8e8e8);
    font: inherit;
    font-size: 0.875rem;
    text-align: left;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    cursor: pointer;
  }

  .event-quests__quest:hover {
    color: var(--color-accent, #c9a227);
  }

  .event-quests__phrase {
    padding: 0.1rem 0.35rem;
    border: 0;
    border-radius: var(--radius-sm, 4px);
    background: transparent;
    color: var(--color-fg-muted, #9a9a9a);
    font: inherit;
    font-size: 0.78rem;
    white-space: nowrap;
    cursor: pointer;
    text-align: right;
  }

  .event-quests__phrase:hover {
    color: var(--color-accent, #c9a227);
    background: color-mix(in srgb, var(--color-accent, #c9a227) 10%, transparent);
  }

  @media (max-width: 520px) {
    .event-quests__row {
      grid-template-columns: minmax(0, 1fr);
    }

    .event-quests__phrase {
      white-space: normal;
    }
  }
</style>
