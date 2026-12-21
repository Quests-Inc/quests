<script lang="ts">
  import { onMount } from 'svelte'
  import { refreshTemplates, templateStore } from '@/entities/template'
  import { emitTemplate, updateTemplate } from '@/shared/api/client.ts'
  import { deleteEventTemplate, listEventTemplateEvents, listEventTemplates, updateEventTemplate } from '@/shared/api/events.ts'
  import type { EventTemplateRead } from '@/shared/api/journal.gen'
  import { parseRecurrence, recurrenceLabel } from '@/shared/lib/recurrence.ts'
  import { parseApiDate } from '@/shared/lib/time.ts'
  import { toast } from '@/shared/lib/toasts.svelte.ts'
  import ConfirmModal from '@/shared/ui/ConfirmModal.svelte'
  import EmptyState from '@/shared/ui/EmptyState.svelte'
  import EntityIcon from '@/shared/ui/EntityIcon.svelte'
  import Icon from '@/shared/ui/Icon.svelte'
  import MarkdownBody from '@/shared/ui/MarkdownBody.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import Picker from '@/shared/ui/Picker.svelte'
  import QuickCards from '@/shared/ui/QuickCards.svelte'
  import SidebarLayout from '@/shared/ui/SidebarLayout.svelte'
  import SidebarTools from '@/shared/ui/SidebarTools.svelte'
  import EventTemplateEditor from './EventTemplateEditor.svelte'
  import TemplatesModal from './TemplatesModal.svelte'

  let {
    focusId = null,
    focusEventId = null,
    onClose,
    onChanged,
    onOpenEvent,
    onOpenSecrets,
  }: {
    focusId?: number | null
    focusEventId?: number | null
    onClose?: () => void
    onChanged?: () => void
    onOpenEvent?: (id: number) => void
    onOpenSecrets?: (id: number) => void
  } = $props()

  type Selection =
    | { kind: 'quest'; id: number }
    | { kind: 'event'; id: number | 'new' }
    | null

  const FREQ_OPTIONS = [
    { id: 'daily', label: 'День', color: '#8ec07c' },
    { id: 'weekly', label: 'Неделя', color: '#5a8a9a' },
    { id: 'monthly', label: 'Месяц', color: '#c9a227' },
    { id: 'yearly', label: 'Год', color: '#b16286' },
    { id: 'cycle', label: 'Цикл', color: '#d79921' },
  ]

  function freqShortLabel(rec?: string | null, fallbackFreq?: string) {
    const f = rec ? parseRecurrence(rec).freq : (fallbackFreq || 'daily').toLowerCase()
    const map: Record<string, string> = {
      daily: 'день',
      weekly: 'неделя',
      monthly: 'месяц',
      yearly: 'год',
      cycle: 'цикл',
    }
    return map[f] || f
  }

  function freqColor(rec?: string | null, fallbackFreq?: string) {
    const f = rec ? parseRecurrence(rec).freq : (fallbackFreq || 'daily').toLowerCase()
    return FREQ_OPTIONS.find((o) => o.id === f)?.color
  }

  let search = $state('')
  /** all -> on -> off -> all */
  let stateFilter = $state<'all' | 'on' | 'off'>('all')
  let freqFilter = $state('')
  let foldQuests = $state(false)
  let foldEvents = $state(false)
  let selection = $state<Selection>(null)

  let qtModalOpen = $state(false)
  let qtModalFocusId = $state<number | null>(null)
  let qtModalStartCreate = $state(false)
  let etEditing = $state(false)
  let etRecent = $state<{ id: number; title: string; starts_at: string }[]>([])
  let etDeleteOpen = $state(false)

  let eventTemplates = $state<EventTemplateRead[]>([])
  let questTemplates = $derived(templateStore.list)

  function cycleState() {
    stateFilter = stateFilter === 'all' ? 'on' : stateFilter === 'on' ? 'off' : 'all'
  }

  let stateIcon = $derived(stateFilter === 'all' ? 'layers' : stateFilter === 'on' ? 'eye' : 'eye-off')
  let stateTitle = $derived(
    stateFilter === 'all'
      ? 'Все шаблоны — клик: только включённые'
      : stateFilter === 'on'
        ? 'Только включённые — клик: только выключенные'
        : 'Только выключенные — клик: все',
  )

  function matchesFilters(title: string, enabled: boolean, rec?: string | null, fallbackFreq?: string) {
    const q = search.trim().toLowerCase()
    if (q && !title.toLowerCase().includes(q)) return false
    if (stateFilter === 'on' && !enabled) return false
    if (stateFilter === 'off' && enabled) return false
    if (freqFilter) {
      const f = rec ? parseRecurrence(rec).freq : (fallbackFreq || 'daily').toLowerCase()
      if (f !== freqFilter) return false
    }
    return true
  }

  let filteredQuests = $derived(
    questTemplates.filter((qt) => matchesFilters(qt.title || '', Boolean(qt.enabled), qt.recurrence, qt.freq)),
  )
  let filteredEvents = $derived(
    eventTemplates.filter((et) => matchesFilters(et.title || '', Boolean(et.enabled), et.recurrence)),
  )

  let selectedQuestTpl = $derived(
    selection?.kind === 'quest' ? (questTemplates.find((q) => q.id === selection!.id) ?? null) : null,
  )
  let selectedEventTpl = $derived(
    selection?.kind === 'event' && typeof selection.id === 'number'
      ? (eventTemplates.find((e) => e.id === selection!.id) ?? null)
      : null,
  )

  let allQuickCards = $derived([
    ...eventTemplates.slice(0, 4).map((et) => ({
      id: `event:${et.id}`,
      title: et.title,
      icon: et.icon || 'calendar',
      color: et.color || undefined,
      meta: `${recurrenceLabel(et.recurrence)}${et.all_day ? '' : ` · ${et.start_time}`}`,
    })),
    ...questTemplates.slice(0, 4).map((qt) => ({
      id: `quest:${qt.id}`,
      title: qt.title,
      icon: 'scroll',
      meta: qt.recurrence ? recurrenceLabel(qt.recurrence) : qt.freq,
    })),
  ])

  function onQuickSelect(raw: string | number) {
    const s = String(raw)
    if (s.startsWith('event:')) selection = { kind: 'event', id: Number(s.slice(6)) }
    else if (s.startsWith('quest:')) selection = { kind: 'quest', id: Number(s.slice(6)) }
  }

  async function reloadEvents() {
    try {
      const rows = await listEventTemplates()
      eventTemplates = Array.isArray(rows) ? rows : []
    } catch {
      eventTemplates = []
    }
  }

  onMount(() => {
    void refreshTemplates()
    void reloadEvents()
  })

  $effect(() => {
    if (focusId != null) selection = { kind: 'quest', id: focusId }
  })

  $effect(() => {
    if (focusEventId != null) {
      selection = { kind: 'event', id: focusEventId }
      etEditing = false
    }
  })

  $effect(() => {
    if (selection?.kind === 'event' && typeof selection.id === 'number') {
      const id = selection.id
      void listEventTemplateEvents(id)
        .then((rows) => {
          etRecent = Array.isArray(rows) ? rows : []
        })
        .catch(() => {
          etRecent = []
        })
    } else {
      etRecent = []
    }
  })

  async function toggleEventEnabled(tpl: EventTemplateRead) {
    try {
      await updateEventTemplate(tpl.id, { enabled: !tpl.enabled })
      await reloadEvents()
      onChanged?.()
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), { kind: 'error' })
    }
  }

  async function confirmDeleteEventTpl() {
    if (!selectedEventTpl) return
    try {
      await deleteEventTemplate(selectedEventTpl.id)
      etDeleteOpen = false
      selection = null
      etEditing = false
      await reloadEvents()
      toast('Шаблон события удалён', { kind: 'success', ttl: 1600 })
      onChanged?.()
    } catch (err) {
      etDeleteOpen = false
      toast(err instanceof Error ? err.message : String(err), { kind: 'error' })
    }
  }

  function formatShortDate(iso: string) {
    const d = parseApiDate(iso)
    return d ? d.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short', year: 'numeric' }) : iso
  }

  function onWindowKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || e.defaultPrevented || qtModalOpen || selection == null) return
    const target = e.target as HTMLElement | null
    if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return
    selection = null
  }

  function openCreateQuest() {
    qtModalFocusId = null
    qtModalStartCreate = true
    qtModalOpen = true
  }

  function openEditQuest(id: number) {
    qtModalFocusId = id
    qtModalStartCreate = false
    qtModalOpen = true
  }

  async function toggleQuestEnabled(id: number, enabled: boolean) {
    try {
      await updateTemplate(id, { enabled: !enabled })
      await refreshTemplates()
      onChanged?.()
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), { kind: 'error' })
    }
  }

  async function emitNow(id: number) {
    try {
      await emitTemplate(id)
      toast('Квест создан из шаблона', { kind: 'success', ttl: 1800 })
      onChanged?.()
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), { kind: 'error' })
    }
  }

  void onClose
</script>

<svelte:window onkeydown={onWindowKeydown} />

<SidebarLayout key="templates" hasSelection={selection != null} class="journal__body">
  {#snippet sidebar()}
    <aside class="sidebar" aria-label="Шаблоны">
      <SidebarTools bind:value={search} placeholder="Поиск..." label="Поиск шаблонов">
        <div class="sidebar__scope">
          <div class="sidebar__scope-pick">
            <Picker
              kind="plain"
              options={FREQ_OPTIONS}
              bind:value={freqFilter}
              label="Период"
              noneLabel="Любой период"
              searchable={false}
            />
          </div>
          <button
            type="button"
            class="sidebar__showall"
            class:sidebar__showall--on={stateFilter !== 'all'}
            aria-label={stateTitle}
            title={stateTitle}
            onclick={cycleState}
          >
            <Icon name={stateIcon} size={16} />
          </button>
        </div>
      </SidebarTools>

      <div class="sidebar__list" aria-label="Список шаблонов">
        <div
          class="quest-subgroup"
          style:--cat-color="var(--color-accent, #c9a227)"
        >
          <button
            type="button"
            class="quest-subgroup__toggle"
            aria-expanded={!foldQuests}
            onclick={() => (foldQuests = !foldQuests)}
          >
            <span class="quest-subgroup__swatch" aria-hidden="true"></span>
            <span class="quest-subgroup__label">Квесты</span>
            <span class="quest-subgroup__hint">{filteredQuests.length}</span>
            <span class="quest-subgroup__chevron" aria-hidden="true">
              <Icon name={foldQuests ? 'chevron-right' : 'chevron-down'} size={12} />
            </span>
          </button>
          {#if !foldQuests}
            <div class="quest-subgroup__body">
              {#each filteredQuests as qt (qt.id)}
                <button
                  type="button"
                  class="quest-row tpl-row"
                  class:quest-row--active={selection?.kind === 'quest' && selection.id === qt.id}
                  class:quest-row--inactive={!qt.enabled}
                  onclick={() => (selection = { kind: 'quest', id: qt.id })}
                >
                  <span class="quest-row__top">
                    <span class="quest-row__title">{qt.title}</span>
                  </span>
                  <span class="quest-row__meta">
                    <span class="quest-row__meta-left tpl-meta">
                      <span class="period-badge tpl-badge" style:color={freqColor(qt.recurrence, qt.freq)}>{freqShortLabel(qt.recurrence, qt.freq)}</span>
                      {#if !qt.enabled}
                        <span class="status">выключен</span>
                      {/if}
                    </span>
                  </span>
                </button>
              {/each}
              {#if filteredQuests.length === 0}
                <p class="tpl-empty-row">Ничего не найдено</p>
              {/if}
            </div>
          {/if}
        </div>

        <div
          class="quest-subgroup"
          style:--cat-color="var(--color-info, #5a8a9a)"
        >
          <button
            type="button"
            class="quest-subgroup__toggle"
            aria-expanded={!foldEvents}
            onclick={() => (foldEvents = !foldEvents)}
          >
            <span class="quest-subgroup__swatch" aria-hidden="true"></span>
            <span class="quest-subgroup__label">События</span>
            <span class="quest-subgroup__hint">{filteredEvents.length}</span>
            <span class="quest-subgroup__chevron" aria-hidden="true">
              <Icon name={foldEvents ? 'chevron-right' : 'chevron-down'} size={12} />
            </span>
          </button>
          {#if !foldEvents}
            <div class="quest-subgroup__body">
              {#each filteredEvents as et (et.id)}
                <button
                  type="button"
                  class="quest-row tpl-row"
                  style:--row-color={et.color || '#5a8a9a'}
                  class:quest-row--active={selection?.kind === 'event' && selection.id === et.id}
                  class:quest-row--inactive={!et.enabled}
                  onclick={() => (selection = { kind: 'event', id: et.id })}
                >
                  <span class="quest-row__top">
                    <span class="quest-row__title">{et.title}</span>
                  </span>
                  <span class="quest-row__meta">
                    <span class="quest-row__meta-left tpl-meta">
                      <span class="period-badge tpl-badge" style:color={freqColor(et.recurrence)}>{freqShortLabel(et.recurrence)}</span>
                      {#if !et.all_day}
                        <span class="tpl-time">{et.start_time}</span>
                      {/if}
                      {#if !et.enabled}
                        <span class="status">выключен</span>
                      {/if}
                    </span>
                  </span>
                </button>
              {/each}
              {#if filteredEvents.length === 0}
                <p class="tpl-empty-row">Ничего не найдено</p>
              {/if}
            </div>
          {/if}
        </div>
      </div>
    </aside>
  {/snippet}

  <div class="detail">
    {#if selection?.kind === 'event' && selectedEventTpl}
      <article class="qt-detail">
        <header class="qt-detail__head">
          <div class="qt-detail__title-wrap">
            <div class="qt-detail__title-row">
              <span class="qt-detail__icon" style:color={selectedEventTpl.color || '#5a8a9a'}>
                <EntityIcon icon={selectedEventTpl.icon || 'calendar'} size="md" />
              </span>
              <h2>{selectedEventTpl.title}</h2>
            </div>
            <div class="qt-detail__badges">
              <span class="qt-detail__badge" style:color={freqColor(selectedEventTpl.recurrence)}>
                <Icon name="repeat" size={12} />
                <span>{recurrenceLabel(selectedEventTpl.recurrence)}</span>
              </span>
              <span class="qt-detail__badge">
                {selectedEventTpl.all_day ? 'весь день' : selectedEventTpl.start_time}
              </span>
              {#if !selectedEventTpl.enabled}
                <span class="qt-detail__badge">выключен</span>
              {/if}
            </div>
          </div>
          <div class="qt-detail__actions">
            <button type="button" class="btn btn--ghost" onclick={() => toggleEventEnabled(selectedEventTpl)}>
              {selectedEventTpl.enabled ? 'На паузу' : 'Включить'}
            </button>
            <button type="button" class="btn btn--ghost qt-detail__icon-btn" onclick={() => (etDeleteOpen = true)} title="Удалить" aria-label="Удалить">
              <Icon name="delete" size={14} />
            </button>
            <button type="button" class="btn btn--accent qt-detail__icon-btn" onclick={() => (etEditing = true)} title="Изменить" aria-label="Изменить">
              <Icon name="edit" size={14} />
            </button>
          </div>
        </header>
        {#if selectedEventTpl.description?.trim()}
          <div class="qt-detail__body">
            <MarkdownBody source={selectedEventTpl.description} />
          </div>
        {/if}
        <section class="qt-detail__section">
          <h3>События из этого шаблона ({etRecent.length})</h3>
          {#if etRecent.length > 0}
            <ul class="qt-detail__events">
              {#each etRecent as ev (ev.id)}
                <li>
                  <button type="button" class="qt-detail__evlink" onclick={() => onOpenEvent?.(ev.id)}>
                    <span>{ev.title}</span>
                    <span class="qt-detail__evdate">{formatShortDate(ev.starts_at)}</span>
                  </button>
                </li>
              {/each}
            </ul>
          {:else}
            <p class="qt-detail__empty">Ещё не создано ни одного события.</p>
          {/if}
        </section>
      </article>
    {:else if selection?.kind === 'quest' && selectedQuestTpl}
      <article class="qt-detail">
        <header class="qt-detail__head">
          <div class="qt-detail__title-wrap">
            <h2>{selectedQuestTpl.title}</h2>
            <div class="qt-detail__badges">
              <span class="qt-detail__badge">
                <Icon name="repeat" size={12} />
                <span>{selectedQuestTpl.recurrence ? recurrenceLabel(selectedQuestTpl.recurrence) : selectedQuestTpl.freq}</span>
              </span>
              {#if !selectedQuestTpl.enabled}
                <span class="qt-detail__badge">выключен</span>
              {/if}
              {#if selectedQuestTpl.steps?.length}
                <span class="qt-detail__badge">{selectedQuestTpl.steps.length} шаг.</span>
              {/if}
            </div>
          </div>
          <div class="qt-detail__actions">
            <button type="button" class="btn btn--ghost" onclick={() => emitNow(selectedQuestTpl.id)}>
              <Icon name="renew" size={14} />
              Создать сейчас
            </button>
            <button
              type="button"
              class="btn btn--ghost"
              onclick={() => toggleQuestEnabled(selectedQuestTpl.id, Boolean(selectedQuestTpl.enabled))}
            >
              {selectedQuestTpl.enabled ? 'На паузу' : 'Включить'}
            </button>
            {#if onOpenSecrets}
              <button type="button" class="btn btn--ghost" onclick={() => onOpenSecrets?.(selectedQuestTpl.id)} title="Секреты">
                <Icon name="key" size={14} />
              </button>
            {/if}
            <button type="button" class="btn btn--accent qt-detail__icon-btn" onclick={() => openEditQuest(selectedQuestTpl.id)} title="Изменить" aria-label="Изменить">
              <Icon name="edit" size={14} />
            </button>
          </div>
        </header>
        {#if selectedQuestTpl.description?.trim()}
          <p class="qt-detail__desc">{selectedQuestTpl.description}</p>
        {/if}
      </article>
    {:else}
      <EmptyState variant="panel" icon="repeat">
        {#snippet heading()}
          Выберите шаблон слева или создайте новый:
          <button type="button" class="es-link" onclick={openCreateQuest}>квест</button>
          ·
          <button type="button" class="es-link" onclick={() => (selection = { kind: 'event', id: 'new' })}>событие</button>
        {/snippet}
        {#snippet children()}
          {#if allQuickCards.length}
            <QuickCards label="Активные и недавние" items={allQuickCards} onSelect={onQuickSelect} />
          {/if}
        {/snippet}
      </EmptyState>
    {/if}
  </div>
</SidebarLayout>

<TemplatesModal
  open={qtModalOpen}
  focusId={qtModalFocusId}
  startCreate={qtModalStartCreate}
  onClose={() => {
    qtModalOpen = false
    qtModalFocusId = null
    qtModalStartCreate = false
  }}
  onChanged={() => {
    void refreshTemplates()
    onChanged?.()
  }}
  {onOpenSecrets}
/>

<ModalShell
  open={Boolean(selection?.kind === 'event' && (selection.id === 'new' || etEditing))}
  onClose={() => {
    etEditing = false
    if (selection?.kind === 'event' && selection.id === 'new') selection = null
  }}
  labelledby="event-tpl-modal-title"
  maxWidth="44rem"
>
  <EventTemplateEditor
    template={selection?.kind === 'event' && selection.id === 'new' ? null : selectedEventTpl}
    onSaved={(saved) => {
      void reloadEvents()
      selection = { kind: 'event', id: saved.id }
      etEditing = false
      onChanged?.()
    }}
    onDeleted={() => {
      void reloadEvents()
      selection = null
      etEditing = false
      onChanged?.()
    }}
    {onOpenEvent}
  />
</ModalShell>

<ConfirmModal
  open={etDeleteOpen}
  title="Удалить шаблон события?"
  message={selectedEventTpl ? `Удалить серию «${selectedEventTpl.title}»? Уже созданные события останутся в календаре.` : ''}
  confirmLabel="Удалить"
  onCancel={() => (etDeleteOpen = false)}
  onConfirm={confirmDeleteEventTpl}
/>

<style>
  .tpl-row {
    min-width: 0;
    overflow: hidden;
  }

  .tpl-meta {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    width: 100%;
    min-width: 0;
    overflow: hidden;
    flex-wrap: nowrap;
  }

  .tpl-badge {
    display: inline-block;
    flex: 0 1 auto;
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tpl-time {
    flex: none;
    font-family: var(--font-mono, monospace);
    font-size: 0.7rem;
    color: var(--color-fg-subtle, #888);
  }

  :global(.sidebar__scope-pick .picker) {
    box-sizing: border-box;
    height: 2.25rem;
    border-radius: var(--radius-lg, 12px);
    border-color: var(--color-border-strong, #4a4a4a);
    background: var(--color-bg-muted, #242424);
  }

  .qt-detail__title-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .qt-detail__icon {
    display: inline-flex;
    align-items: center;
    flex: none;
  }

  .qt-detail__body {
    font-size: 0.92rem;
    line-height: 1.55;
    color: var(--color-fg, #e8e8e8);
  }

  .qt-detail__section {
    display: grid;
    gap: 0.45rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--color-border, #333);
  }

  .qt-detail__section h3 {
    margin: 0;
    font-size: 0.72rem;
    font-weight: 600;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--color-fg-subtle, #888);
  }

  .qt-detail__events {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.3rem;
  }

  .qt-detail__evlink {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    padding: 0.45rem 0.65rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-md, 6px);
    background: var(--color-bg-raised, #1a1a1a);
    color: var(--color-fg, #e8e8e8);
    font: inherit;
    font-size: 0.86rem;
    cursor: pointer;
  }

  .qt-detail__evlink:hover {
    border-color: var(--color-accent, #c9a227);
  }

  .qt-detail__evdate {
    font-size: 0.76rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .tpl-empty-row {
    margin: 0;
    padding: 0.4rem 0.7rem;
    font-size: var(--text-xs, 0.75rem);
    color: var(--color-fg-subtle, #6e6e6e);
  }

  .qt-detail {
    display: grid;
    gap: 1rem;
    padding: 1.25rem 1.5rem;
  }

  .qt-detail__head {
    display: flex;
    flex-wrap: nowrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
  }

  .qt-detail__title-wrap {
    display: grid;
    gap: 0.45rem;
    min-width: 0;
  }

  .qt-detail__title-wrap h2 {
    margin: 0;
    font-family: var(--font-display, Georgia, serif);
    font-size: 1.35rem;
  }

  .qt-detail__badges {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }

  .qt-detail__badge {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.16rem 0.5rem;
    border-radius: 999px;
    border: 1px solid var(--color-border, #333);
    font-size: 0.72rem;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .qt-detail__actions {
    display: flex;
    flex-wrap: nowrap;
    flex: none;
    gap: 0.4rem;
  }

  .qt-detail__icon-btn {
    width: 2.25rem;
    padding: 0;
  }

  .qt-detail__empty {
    margin: 0;
    font-size: 0.85rem;
    color: var(--color-fg-subtle, #777);
  }

  .qt-detail__desc {
    margin: 0;
    white-space: pre-wrap;
    font-size: 0.9rem;
    line-height: 1.5;
    color: var(--color-fg-muted, #b5b5b5);
  }
</style>
