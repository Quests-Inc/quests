<script lang="ts">
  import { untrack } from 'svelte'
  import {
    clearEventIcon,
    createEvent,
    deleteEvent,
    listAttachments,
    materializeEventTemplate,
    updateEvent,
    uploadAttachment,
    uploadEventIcon,
  } from '@/shared/api/client.ts'
  import type { AttachmentView } from '@/shared/api/knowledge_http.gen'
  import { EVENT_COLOR, EVENT_ICONS, eventPhrase } from '@/shared/lib/event.ts'
  import { ColorIconPicker } from '@/entities/questline'
  import type { EventRead } from '@/shared/api/journal.gen'
  import ConfirmModal from '@/shared/ui/ConfirmModal.svelte'
  import ModalFoot from '@/shared/ui/ModalFoot.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import { eventBoundsIso, inclusiveEndDate, isoParts, todayDateStr } from '../model/eventBounds.ts'
  import EventCoverFields from './EventCoverFields.svelte'
  import EventOffsetModal from './EventOffsetModal.svelte'
  import EventWhenFields from './EventWhenFields.svelte'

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
  let iconUrl = $state<string | null>(null)
  let pendingFile = $state<File | null>(null)
  let clearCustom = $state(false)
  let attachments = $state<AttachmentView[]>([])
  let coverAttachmentId = $state<number | null>(null)
  let coverFocus = $state(50)
  let pendingCoverFile = $state<File | null>(null)
  let clearCover = $state(false)
  let allDay = $state(true)
  let startDate = $state('')
  let startHour = $state('00')
  let startMinute = $state('00')
  let endDate = $state('')
  let endHour = $state('00')
  let endMinute = $state('00')
  let rangeError = $state('')
  let saving = $state(false)
  let deleting = $state(false)
  let deleteOpen = $state(false)
  let offsetQuest = $state<NonNullable<typeof quests>[number] | null>(null)
  let formError = $state('')

  void labels
  void onRef

  function pluralQuests(n: number) {
    const mod10 = n % 10
    const mod100 = n % 100
    if (mod10 === 1 && mod100 !== 11) return `${n} квест`
    if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${n} квеста`
    return `${n} квестов`
  }

  $effect(() => {
    if (!open) return
    const ev = event
    const key = dayKey
    untrack(() => {
      formError = ''
      pendingFile = null
      clearCustom = false
      pendingCoverFile = null
      clearCover = false
      if (ev?.id) {
        const isAllDay = Boolean(ev.all_day)
        title = ev.title
        description = ev.description || ''
        color = ev.color || EVENT_COLOR
        icon = ev.icon || 'calendar'
        iconUrl = ev.icon_url || null
        coverAttachmentId = ev.cover_attachment_id ?? null
        coverFocus = typeof ev.cover_focus === 'number' ? ev.cover_focus : 50
        void listAttachments('event', ev.id, { stat: false })
          .then((rows) => {
            attachments = Array.isArray(rows) ? rows : []
          })
          .catch(() => {
            attachments = []
          })
        allDay = isAllDay
        const start = isoParts(ev.starts_at)
        startDate = start.date
        startHour = start.hour
        startMinute = start.minute
        if (isAllDay) {
          endDate = inclusiveEndDate(ev.ends_at) || start.date
          endHour = '00'
          endMinute = '00'
        } else {
          const end = isoParts(ev.ends_at)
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
      attachments = []
      coverAttachmentId = null
      coverFocus = 50
      allDay = true
      startDate = fallbackDay
      endDate = fallbackDay
      startHour = '12'
      startMinute = '00'
      endHour = '13'
      endMinute = '00'
    })
  })

  const linkedQuests = $derived(event?.id ? quests.filter((q) => q.event_id === event.id) : [])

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
    const { start, end } = eventBoundsIso(allDay, startDate, startHour, startMinute, endDate, endHour, endMinute)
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
        cover_attachment_id: clearCover ? null : coverAttachmentId,
        cover_focus: Math.round(coverFocus),
      }
      let saved = event?.id ? await updateEvent(event.id, payload) : await createEvent(payload)
      if (pendingFile && saved?.id) {
        saved = await uploadEventIcon(saved.id, pendingFile)
      } else if (clearCustom && event?.id && iconUrl) {
        saved = await clearEventIcon(event.id)
      }
      if (pendingCoverFile && saved?.id) {
        const uploaded = await uploadAttachment('event', saved.id, pendingCoverFile)
        saved = await updateEvent(saved.id, {
          cover_attachment_id: uploaded.id,
          cover_focus: Math.round(coverFocus),
        })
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
      if (event.template_id && event.occurrence_date) {
        await materializeEventTemplate(event.template_id, event.occurrence_date, true)
      } else {
        await deleteEvent(event.id)
      }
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

<ModalShell {open} {onClose} labelledby="event-title" closeDisabled={saving || deleting}>
  <form class="modal__form" onsubmit={onSubmit}>
    <ModalHead id="event-title" title={event?.id ? 'Событие' : 'Новое событие'} icon="calendar" {onClose} closeDisabled={saving || deleting} />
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
    <EventCoverFields {title} eventId={event?.id ?? 0} {attachments} bind:coverAttachmentId bind:coverFocus bind:pendingFile={pendingCoverFile} bind:clearCover />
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
            {event.template_id && event.occurrence_date ? 'Пропустить дату' : 'Удалить'}
          </button>
        {/if}
      {/snippet}
    </ModalFoot>
  </form>
</ModalShell>

<ConfirmModal
  open={deleteOpen}
  title={event?.template_id && event?.occurrence_date ? 'Пропустить дату?' : 'Удалить событие?'}
  message={event?.template_id && event?.occurrence_date
    ? `Скрыть «${title}» за ${event.occurrence_date} из календаря? Шаблон серии не изменится.`
    : title
      ? linkedQuests.length
        ? `Удалить «${title}»? ${pluralQuests(linkedQuests.length)} останутся с уже вычисленным сроком.`
        : `Удалить «${title}»?`
      : ''}
  confirmLabel={event?.template_id && event?.occurrence_date ? 'Пропустить' : 'Удалить'}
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
      text-align: left;
    }
  }
</style>
