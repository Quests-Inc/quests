<script lang="ts">
  import { onMount } from 'svelte'
  import { listEvents } from '@/shared/api/client.ts'
  import type { EventRead } from '@/shared/api/journal.gen'
  import { parseApiDate } from '@/shared/lib/time.ts'
  import { questCatalog } from '@/entities/quest'
  import { ActivityCalendar, dayKey } from '@/widgets/activity-calendar'
  import EventModal from './EventModal.svelte'
  import EventPosterModal from './EventPosterModal.svelte'

  let {
    labels = {},
    onRef,
    onSelectQuest,
    onCreateQuest,
    onQuestContextMenu,
    onOpenHistory,
    onChanged,
  }: {
    labels?: Record<string, string>
    onRef?: (kind: string, id: number) => void
    onSelectQuest?: (id: number) => void
    onCreateQuest?: (eventId: number) => void
    onQuestContextMenu?: (event: MouseEvent, id: number) => void
    onOpenHistory?: (dayKey: string) => void
    onChanged?: () => void
  } = $props()

  let quests = $derived(questCatalog.list)
  let events: EventRead[] = $state([])
  let modalOpen = $state(false)
  let posterOpen = $state(false)
  let viewingId = $state<number | null>(null)
  let viewing = $derived(viewingId != null ? (events.find((e) => e.id === viewingId) ?? null) : null)
  let editing: EventRead | null = $state(null)
  let createDay = $state('')
  let focusReq: { key: string; n: number } | null = $state(null)
  let focusN = 0

  async function reload() {
    try {
      const list = await listEvents()
      events = Array.isArray(list) ? list : []
    } catch {
      events = []
    }
    if (pendingId) openById(pendingId)
  }

  let pendingId = 0

  function focusEventDay(row: EventRead) {
    const start = parseApiDate(row.starts_at)
    if (!start) return
    focusN += 1
    focusReq = { key: dayKey(start), n: focusN }
  }

  function openById(id: number) {
    const row = events.find((e) => e.id === id)
    if (!row) {
      pendingId = id
      return
    }
    pendingId = 0
    focusEventDay(row)
    viewingId = row.id
    posterOpen = true
  }

  onMount(() => {
    void reload()
    const onLive = () => { void reload() }
    const onOpen = (e: Event) => openById(Number((e as CustomEvent).detail))
    window.addEventListener('quests:events-changed', onLive)
    window.addEventListener('quests:open-event', onOpen)
    return () => {
      window.removeEventListener('quests:events-changed', onLive)
      window.removeEventListener('quests:open-event', onOpen)
    }
  })

  function openCreate(dayKey: string) {
    editing = null
    createDay = dayKey
    modalOpen = true
  }

  function openPoster(event: EventRead) {
    viewingId = event.id
    posterOpen = true
  }

  function openEdit(event: EventRead) {
    posterOpen = false
    editing = event
    createDay = ''
    modalOpen = true
  }
</script>

<div class="journal__calendar">
  <ActivityCalendar
    {quests}
    {events}
    {labels}
    {focusReq}
    {onRef}
    {onSelectQuest}
    {onQuestContextMenu}
    {onOpenHistory}
    onCreateEvent={openCreate}
    onEditEvent={openPoster}
  />
</div>

<EventPosterModal
  open={posterOpen}
  event={viewing}
  {quests}
  {labels}
  onClose={() => (posterOpen = false)}
  onEdit={() => {
    if (viewing) openEdit(viewing)
  }}
  onSaved={() => {
    void reload()
    onChanged?.()
  }}
  onOpenQuest={onSelectQuest}
  {onCreateQuest}
  {onRef}
/>

<EventModal
  open={modalOpen}
  event={editing}
  dayKey={createDay}
  {labels}
  onClose={() => (modalOpen = false)}
  onSaved={() => {
    void reload()
    onChanged?.()
  }}
  {quests}
  onOpenQuest={onSelectQuest}
  {onRef}
/>
