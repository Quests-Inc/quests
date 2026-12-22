<script lang="ts">
  import { untrack } from 'svelte'
  import { isRaster, thumbSrc } from '@/entities/attachment'
  import { statusColor } from '@/entities/quest'
  import {
    attachmentDownloadUrl,
    listAttachments,
    updateEvent,
    uploadAttachment,
  } from '@/shared/api/client.ts'
  import type { AttachmentView } from '@/shared/api/knowledge_http.gen'
  import type { EventRead } from '@/shared/api/journal.gen'
  import { copyText } from '@/shared/lib/clipboard.ts'
  import { eventPhrase } from '@/shared/lib/event.ts'
  import { recurrenceLabel } from '@/shared/lib/recurrence.ts'
  import { attachmentImage, showImages } from '@/shared/lib/imageViewer.svelte.ts'
  import { parseApiDate } from '@/shared/lib/time.ts'
  import { toast } from '@/shared/lib/toasts.svelte.ts'
  import ContextMenu from '@/shared/ui/ContextMenu.svelte'
  import EntityIcon from '@/shared/ui/EntityIcon.svelte'
  import Icon from '@/shared/ui/Icon.svelte'
  import MarkdownBody from '@/shared/ui/MarkdownBody.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import EventCoverLibraryModal from './EventCoverLibraryModal.svelte'
  import EventCoverModal from './EventCoverModal.svelte'
  import EventIconModal from './EventIconModal.svelte'
  import EventLinkQuestModal from './EventLinkQuestModal.svelte'
  import EventOffsetModal from './EventOffsetModal.svelte'
  import EventWhenModal from './EventWhenModal.svelte'
  import './eventPoster.css'

  type LinkedQuest = {
    id: number
    title?: string
    status?: string
    deadline_at?: string | null
    progress_label?: string | null
    steps_done?: number
    steps_total?: number
    event_id?: number | null
    event_edge?: string
    event_dir?: string
    event_offset_seconds?: number | null
  }

  let {
    open = false,
    event = null,
    quests = [],
    labels = {},
    onClose,
    onEdit,
    onSaved,
    onOpenQuest,
    onCreateQuest,
    onMaterialize,
    onOpenTemplate,
    onRef,
  }: {
    open: boolean
    event: EventRead | null
    quests?: LinkedQuest[]
    labels?: Record<string, string>
    onClose: () => void
    onEdit: () => void
    onSaved: () => void
    onOpenQuest?: (id: number) => void
    onCreateQuest?: (eventId: number) => void
    onMaterialize?: (ev: EventRead) => Promise<EventRead>
    onOpenTemplate?: (templateId: number) => void
    onRef?: (kind: string, id: number, path?: string) => void
  } = $props()

  async function ensureReal(): Promise<EventRead | null> {
    if (!event) return null
    if (!event.virtual || !onMaterialize) return event
    return await onMaterialize(event)
  }

  let offsetQuest = $state<LinkedQuest | null>(null)
  let whenOpen = $state(false)
  let iconOpen = $state(false)
  let coverOpen = $state(false)
  let coverLibraryOpen = $state(false)
  let linkOpen = $state(false)

  let descEditing = $state(false)
  let descDraft = $state('')
  let descSaving = $state(false)
  let descError = $state('')

  let attachments = $state<AttachmentView[]>([])
  let attUploading = $state(false)
  let attInput = $state<HTMLInputElement | null>(null)

  async function reloadAttachments(id: number) {
    try {
      const rows = await listAttachments('event', id, { stat: false })
      attachments = Array.isArray(rows) ? rows.filter((a) => !a.hidden) : []
    } catch {
      attachments = []
    }
  }

  $effect(() => {
    const isOpen = open
    const eid = event?.id
    if (!isOpen || !eid || event?.virtual) {
      attachments = []
      return
    }
    untrack(() => {
      void reloadAttachments(eid)
    })
  })

  let heroMenu = $state({ open: false, x: 0, y: 0 })

  function openHeroMenu(e: MouseEvent) {
    if (!event?.id) return
    e.preventDefault()
    e.stopPropagation()
    heroMenu = { open: true, x: e.clientX, y: e.clientY }
  }

  async function onHeroMenu(id: string) {
    heroMenu.open = false
    if (id === 'copy-id' && event?.id) {
      const text = `event=${event.id}`
      try {
        await copyText(text)
        toast(`Скопировано ${text}`, { kind: 'success', ttl: 1600 })
      } catch (err) {
        toast(err instanceof Error ? err.message : String(err), { kind: 'error' })
      }
      return
    }
    if (id === 'edit') onEdit()
  }

  let heroMenuItems = $derived(
    event?.id
      ? [
          { id: 'copy-id', label: `Копировать event=${event.id}`, icon: 'copy' },
          { id: 'sep-edit', sep: true },
          { id: 'edit', label: 'Изменить событие', icon: 'edit' },
        ]
      : [],
  )

  function openImage(att: AttachmentView) {
    const gallery = attachments.filter(isRaster).map(attachmentImage)
    showImages(gallery, attachmentImage(att).src)
  }

  async function onUploadAtt(e: Event) {
    const input = e.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    input.value = ''
    if (!file || !event?.id || attUploading) return
    attUploading = true
    try {
      const target = await ensureReal()
      if (!target) return
      await uploadAttachment('event', target.id, file)
      await reloadAttachments(target.id)
      onSaved()
    } finally {
      attUploading = false
    }
  }

  async function makeCover(attId: number | null) {
    if (!event?.id) return
    const target = await ensureReal()
    if (!target) return
    await updateEvent(target.id, { cover_attachment_id: attId })
    onSaved()
  }

  const externalCoverId = $derived(
    event?.cover_attachment_id && !attachments.some((a) => a.id === event.cover_attachment_id)
      ? event.cover_attachment_id
      : null,
  )

  let titleEditing = $state(false)
  let titleDraft = $state('')
  let titleSaving = $state(false)

  $effect(() => {
    if (!open) {
      descEditing = false
      descError = ''
      titleEditing = false
    }
  })

  function startTitleEdit(e: Event) {
    e.stopPropagation()
    if (!event) return
    titleDraft = event.title || ''
    titleEditing = true
  }

  async function saveTitle() {
    if (!event?.id || titleSaving || !titleEditing) return
    const next = titleDraft.trim()
    if (!next || next === event.title) {
      titleEditing = false
      return
    }
    titleSaving = true
    try {
      const target = await ensureReal()
      if (!target) return
      await updateEvent(target.id, { title: next })
      titleEditing = false
      onSaved()
    } finally {
      titleSaving = false
    }
  }

  function onTitleKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault()
      void saveTitle()
    } else if (e.key === 'Escape') {
      e.stopPropagation()
      titleEditing = false
    }
  }

  function startDescEdit() {
    if (!event) return
    descDraft = event.description || ''
    descError = ''
    descEditing = true
  }

  async function saveDesc() {
    if (!event?.id || descSaving) return
    descSaving = true
    descError = ''
    try {
      const target = await ensureReal()
      if (!target) return
      await updateEvent(target.id, { description: descDraft.trim() })
      descEditing = false
      onSaved()
    } catch (err) {
      descError = err instanceof Error ? err.message : 'Не сохранилось'
    } finally {
      descSaving = false
    }
  }

  function onDescKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault()
      void saveDesc()
    } else if (e.key === 'Escape') {
      e.stopPropagation()
      descEditing = false
    }
  }

  const linkedQuests = $derived.by(() => {
    if (!event?.id) return []
    return quests
      .filter((q) => q.event_id === event.id)
      .sort((a, b) => {
        const ta = parseApiDate(a.deadline_at ?? undefined)?.getTime() ?? Number.MAX_SAFE_INTEGER
        const tb = parseApiDate(b.deadline_at ?? undefined)?.getTime() ?? Number.MAX_SAFE_INTEGER
        return ta - tb || a.id - b.id
      })
  })

  function pluralDays(n: number) {
    const m10 = n % 10
    const m100 = n % 100
    if (m10 === 1 && m100 !== 11) return `${n} день`
    if (m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14)) return `${n} дня`
    return `${n} дней`
  }

  function formatDuration(ms: number) {
    const mins = Math.round(ms / 60_000)
    if (mins < 60) return `${mins} мин`
    const h = Math.floor(mins / 60)
    const m = mins % 60
    return m ? `${h} ч ${m} мин` : `${h} ч`
  }

  function formatRange(ev: EventRead) {
    const s = parseApiDate(ev.starts_at)
    const e = parseApiDate(ev.ends_at)
    if (!s || !e) return ''
    const fmtDate = (d: Date) => d.toLocaleDateString('ru-RU', { day: 'numeric', month: 'long', year: 'numeric' })
    const fmtTime = (d: Date) => d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
    if (ev.all_day) {
      const endInc = new Date(Math.max(s.getTime(), e.getTime() - 1))
      const days = Math.max(
        1,
        Math.round(
          (new Date(endInc.getFullYear(), endInc.getMonth(), endInc.getDate()).getTime() -
            new Date(s.getFullYear(), s.getMonth(), s.getDate()).getTime()) /
            86_400_000,
        ) + 1,
      )
      if (days === 1) return `${fmtDate(s)} · весь день`
      const left =
        s.getMonth() === endInc.getMonth() && s.getFullYear() === endInc.getFullYear()
          ? `${s.getDate()}–${fmtDate(endInc)}`
          : `${s.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })} — ${fmtDate(endInc)}`
      return `${left} · ${pluralDays(days)}`
    }
    const ms = e.getTime() - s.getTime()
    if (ms <= 0) return `${fmtDate(s)} · ${fmtTime(s)}`
    const sameDay = s.getFullYear() === e.getFullYear() && s.getMonth() === e.getMonth() && s.getDate() === e.getDate()
    if (sameDay) return `${fmtDate(s)} · ${fmtTime(s)} → ${fmtTime(e)} (${formatDuration(ms)})`
    return `${s.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })} ${fmtTime(s)} → ${e.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })} ${fmtTime(e)}`
  }

  function countdown(ev: EventRead): { label: string; state: 'live' | 'soon' | 'future' | 'past' } | null {
    const s = parseApiDate(ev.starts_at)
    const e = parseApiDate(ev.ends_at)
    if (!s || !e) return null
    const now = Date.now()
    if (e.getTime() > s.getTime() && now >= s.getTime() && now < e.getTime()) {
      return { label: 'идёт сейчас', state: 'live' }
    }
    const diff = s.getTime() - now
    if (diff >= 0) {
      const hours = Math.floor(diff / 3_600_000)
      if (hours < 1) return { label: `через ${Math.max(1, Math.floor(diff / 60_000))} мин`, state: 'soon' }
      if (hours < 24) return { label: `через ${hours} ч`, state: 'soon' }
      const days = Math.round(diff / 86_400_000)
      if (days === 1) return { label: 'завтра', state: 'soon' }
      return { label: `через ${days} дн.`, state: 'future' }
    }
    const past = now - (e.getTime() > s.getTime() ? e.getTime() : s.getTime())
    const pastDays = Math.floor(past / 86_400_000)
    if (pastDays >= 1) return { label: `прошло ${pastDays} дн. назад`, state: 'past' }
    const pastHours = Math.floor(past / 3_600_000)
    if (pastHours >= 1) return { label: `прошло ${pastHours} ч назад`, state: 'past' }
    return { label: 'только что прошло', state: 'past' }
  }
</script>

<ModalShell {open} {onClose} labelledby="poster-title" maxWidth="52rem" dialogClass="poster-dialog">
  {#if event}
    {@const evColor = event.color || '#5a8a9a'}
    {@const cd = countdown(event)}
    <div class="poster" style:--event-color={evColor}>
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="poster__hero"
        class:poster__hero--cover={Boolean(event.cover_url)}
        title="Нажмите, чтобы изменить обложку и высоту среза"
        onclick={() => (coverOpen = true)}
        oncontextmenu={openHeroMenu}
      >
        {#if event.cover_url}
          <img
            class="poster__img"
            src={event.cover_url}
            alt=""
            style:object-position={`50% ${event.cover_focus ?? 50}%`}
          />
          <div class="poster__scrim" aria-hidden="true"></div>
        {/if}
        <div class="poster__top-actions" onclick={(e) => e.stopPropagation()}>
          <button type="button" class="poster__action poster__action--icon" onclick={onEdit} title="Изменить событие" aria-label="Изменить событие">
            <Icon name="edit" size={15} />
          </button>
          <button type="button" class="poster__action poster__action--icon" onclick={onClose} title="Закрыть" aria-label="Закрыть">
            <Icon name="close" size={15} />
          </button>
        </div>
        <div class="poster__heading">
          <button
            type="button"
            class="poster__icon-btn"
            onclick={(e) => { e.stopPropagation(); iconOpen = true }}
            title="Изменить цвет и иконку"
            aria-label="Изменить цвет и иконку"
          >
            <EntityIcon icon={event.icon || 'calendar'} iconUrl={event.icon_url || null} size="md" />
          </button>
          {#if titleEditing}
            <!-- svelte-ignore a11y_autofocus -->
            <input
              class="poster__title-input"
              type="text"
              bind:value={titleDraft}
              disabled={titleSaving}
              autofocus
              onclick={(e) => e.stopPropagation()}
              ondblclick={(e) => e.stopPropagation()}
              onkeydown={onTitleKeydown}
              onblur={saveTitle}
            />
          {:else}
            <h2
              id="poster-title"
              class="poster__title"
              title="Двойной клик для изменения названия"
              onclick={(e) => e.stopPropagation()}
              ondblclick={startTitleEdit}
            >
              {event.title}
            </h2>
          {/if}
        </div>
      </div>

      <div class="poster__grid">
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="poster__desc"
          ondblclick={() => { if (!descEditing) startDescEdit() }}
        >
          <div class="poster__sec-row">
            <h3 class="poster__sec">Описание</h3>
            {#if !descEditing}
              <button
                type="button"
                class="poster__mini-btn"
                onclick={startDescEdit}
                title="Редактировать описание"
                aria-label="Редактировать описание"
              >
                <Icon name="edit" size={13} />
              </button>
            {/if}
          </div>
          {#if descEditing}
            <div class="poster__desc-edit">
              <textarea
                rows="6"
                bind:value={descDraft}
                onkeydown={onDescKeydown}
                disabled={descSaving}
                placeholder="Описание в Markdown (можно вставлять note=..., quest=..., questline=...)"
              ></textarea>
              {#if descError}<p class="poster__err" role="alert">{descError}</p>{/if}
              <div class="poster__desc-actions">
                <button type="button" class="btn btn--accent poster__sm-btn" onclick={saveDesc} disabled={descSaving}>
                  {descSaving ? 'Сохраняем…' : 'Сохранить'}
                </button>
                <button type="button" class="btn btn--ghost poster__sm-btn" onclick={() => (descEditing = false)} disabled={descSaving}>
                  Отмена
                </button>
              </div>
            </div>
          {:else if event.description?.trim()}
            <div class="poster__desc-view" title="Двойной клик для редактирования">
              <MarkdownBody source={event.description} {labels} {onRef} host={{ kind: 'event', id: event.id }} />
            </div>
          {:else}
            <p class="poster__empty" title="Двойной клик для редактирования">Описания пока нет.</p>
          {/if}
        </div>

        <aside class="poster__side">
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            class="poster__card poster__card--interactive"
            ondblclick={() => (whenOpen = true)}
            title="Двойной клик для изменения времени"
          >
            <div class="poster__sec-row">
              <h3 class="poster__sec">Время</h3>
              <button
                type="button"
                class="poster__mini-btn"
                onclick={() => (whenOpen = true)}
                title="Изменить время"
                aria-label="Изменить время"
              >
                <Icon name="edit" size={13} />
              </button>
            </div>
            <p class="poster__when">{formatRange(event)}</p>
            {#if event.recurrence || cd}
              <div class="poster__badges">
                {#if event.recurrence}
                  {#if event.template_id}
                    <button
                      type="button"
                      class="poster__badge poster__badge--link"
                      title={`Открыть шаблон события: ${event.recurrence}`}
                      onclick={() => {
                        const tid = event.template_id!
                        onClose()
                        if (onOpenTemplate) onOpenTemplate(tid)
                        else window.dispatchEvent(new CustomEvent('quests:open-event-template', { detail: tid }))
                      }}
                    >
                      <Icon name="repeat" size={12} />
                      <span>{recurrenceLabel(event.recurrence)}</span>
                    </button>
                  {:else}
                    <span class="poster__badge" title={event.recurrence}>
                      <Icon name="repeat" size={12} />
                      <span>{recurrenceLabel(event.recurrence)}</span>
                    </span>
                  {/if}
                {/if}
                {#if cd}
                  <span class="poster__badge poster__badge--{cd.state}">{cd.label}</span>
                {/if}
              </div>
            {/if}
          </div>

          <div class="poster__card">
            <div class="poster__sec-row">
              <h3 class="poster__sec">Привязанные квесты ({event.virtual ? 0 : linkedQuests.length})</h3>
              <div class="poster__sec-actions">
                <button
                  type="button"
                  class="poster__mini-btn"
                  onclick={async () => {
                    const target = await ensureReal()
                    if (target) linkOpen = true
                  }}
                  title="Привязать существующий квест"
                  aria-label="Привязать существующий квест"
                >
                  <Icon name="link" size={13} />
                </button>
                {#if onCreateQuest}
                  <button
                    type="button"
                    class="poster__mini-btn"
                    onclick={() => onCreateQuest?.(event.id)}
                    title="Создать новый квест к этому событию"
                    aria-label="Создать новый квест к этому событию"
                  >
                    <Icon name="add" size={14} />
                  </button>
                {/if}
              </div>
            </div>
            {#if event.virtual || linkedQuests.length === 0}
              <p class="poster__empty">К событию ещё не привязан ни один квест.</p>
            {:else}
              <ul class="poster__quests">
                {#each linkedQuests as q (q.id)}
                  <li class="poster__qrow">
                    <span
                      class="poster__dot"
                      style:background={statusColor(q.status || 'active')}
                      aria-hidden="true"
                    ></span>
                    <button
                      type="button"
                      class="poster__qtitle"
                      onclick={() => onOpenQuest?.(q.id)}
                      title={q.title}
                    >
                      {q.title || `Квест #${q.id}`}
                    </button>
                    {#if q.progress_label || (q.steps_total ?? 0) > 0}
                      <span class="poster__qprog">{q.progress_label || `${q.steps_done ?? 0} / ${q.steps_total}`}</span>
                    {/if}
                    <button
                      type="button"
                      class="poster__qoffset"
                      onclick={() => (offsetQuest = q)}
                      title="Изменить срок относительно события"
                    >
                      {eventPhrase({ ...q, event_id: event.id }, { omitTitle: true })}
                    </button>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>

          <div class="poster__card">
            <div class="poster__sec-row">
              <h3 class="poster__sec">Вложения ({attachments.length})</h3>
              <div class="poster__sec-actions">
                <button
                  type="button"
                  class="poster__mini-btn"
                  onclick={async () => {
                    const target = await ensureReal()
                    if (target) coverLibraryOpen = true
                  }}
                  title="Использовать существующую картинку как обложку"
                  aria-label="Использовать существующую картинку как обложку"
                >
                  <Icon name="link" size={13} />
                </button>
                <button
                  type="button"
                  class="poster__mini-btn"
                  disabled={attUploading}
                  onclick={() => attInput?.click()}
                  title="Загрузить вложение"
                  aria-label="Загрузить вложение"
                >
                  <Icon name="add" size={14} />
                </button>
              </div>
              <input bind:this={attInput} type="file" hidden onchange={onUploadAtt} />
            </div>
            {#if attachments.length > 0 || externalCoverId}
              <ul class="poster__atts">
                {#if externalCoverId}
                  <li class="poster__attrow poster__attrow--external">
                    <button
                      type="button"
                      class="poster__attthumb-btn"
                      aria-label={`Открыть обложку attachment=${externalCoverId}`}
                      onclick={() => {
                        const img = attachmentImage({ id: externalCoverId, filename: event.title || undefined })
                        showImages([img], img.src)
                      }}
                    >
                      <img
                        class="poster__attthumb"
                        src={`/api/attachments/${externalCoverId}/image?preview=1&thumb=128`}
                        alt=""
                        loading="lazy"
                      />
                    </button>
                    <button
                      type="button"
                      class="poster__attname poster__attname--link"
                      onclick={() => {
                        onClose()
                        onRef?.('attachment', externalCoverId)
                      }}
                      title={`Ссылка на чужое вложение: attachment=${externalCoverId}`}
                    >
                      <Icon name="link" size={11} />
                      <span>attachment={externalCoverId}</span>
                    </button>
                    <div class="poster__attacts">
                      <a
                        class="poster__mini-btn"
                        href={`/api/attachments/${externalCoverId}/image`}
                        download={`attachment-${externalCoverId}`}
                        title="Скачать"
                        aria-label="Скачать"
                      >
                        <Icon name="download" size={13} />
                      </a>
                      <button
                        type="button"
                        class="poster__mini-btn poster__mini-btn--on"
                        onclick={() => makeCover(null)}
                        title="Убрать обложку"
                        aria-label="Убрать обложку"
                      >
                        <Icon name="image-open" size={13} />
                      </button>
                    </div>
                  </li>
                {/if}
                {#each attachments as att (att.id)}
                  {@const img = isRaster(att)}
                  <li class="poster__attrow">
                    {#if img}
                      <button
                        type="button"
                        class="poster__attthumb-btn"
                        aria-label={`Открыть изображение ${att.filename}`}
                        onclick={() => openImage(att)}
                      >
                        <img
                          class="poster__attthumb"
                          src={thumbSrc(att)}
                          alt=""
                          loading="lazy"
                        />
                      </button>
                    {:else}
                      <span class="poster__attico" aria-hidden="true"><Icon name="attachment" size={13} /></span>
                    {/if}
                    <button
                      type="button"
                      class="poster__attname"
                      onclick={() => {
                        onClose()
                        onRef?.('attachment', att.id)
                      }}
                      title={`Открыть во вкладке «Вложения»: ${att.filename}`}
                    >
                      {att.filename}
                    </button>
                    <div class="poster__attacts">
                      <a
                        class="poster__mini-btn"
                        href={attachmentDownloadUrl('event', event.id, att.id)}
                        download={att.filename}
                        title="Скачать"
                        aria-label="Скачать"
                      >
                        <Icon name="download" size={13} />
                      </a>
                      {#if img}
                        <button
                          type="button"
                          class="poster__mini-btn"
                          class:poster__mini-btn--on={event.cover_attachment_id === att.id}
                          onclick={() => makeCover(att.id)}
                          title={event.cover_attachment_id === att.id ? 'Текущая обложка' : 'Сделать обложкой'}
                          aria-label="Сделать обложкой"
                        >
                          <Icon name="image-open" size={13} />
                        </button>
                      {/if}
                    </div>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </aside>
      </div>
    </div>
  {/if}
</ModalShell>

<EventWhenModal open={whenOpen} {event} onClose={() => (whenOpen = false)} {onSaved} />
<EventIconModal open={iconOpen} {event} onClose={() => (iconOpen = false)} {onSaved} />
<EventCoverModal
  open={coverOpen}
  {event}
  onClose={() => (coverOpen = false)}
  onSaved={() => {
    if (event?.id) void reloadAttachments(event.id)
    onSaved()
  }}
/>
<EventCoverLibraryModal
  open={coverLibraryOpen}
  currentEventId={event?.id ?? 0}
  selectedId={event?.cover_attachment_id ?? null}
  onClose={() => (coverLibraryOpen = false)}
  onSelect={(att) => {
    void makeCover(att.id)
  }}
/>
<EventLinkQuestModal open={linkOpen} eventId={event?.id ?? 0} {quests} onClose={() => (linkOpen = false)} {onSaved} />
<EventOffsetModal
  open={Boolean(offsetQuest)}
  eventId={event?.id ?? 0}
  quest={offsetQuest}
  onClose={() => (offsetQuest = null)}
  {onSaved}
/>

<ContextMenu
  open={heroMenu.open}
  x={heroMenu.x}
  y={heroMenu.y}
  items={heroMenuItems}
  onSelect={onHeroMenu}
  onClose={() => (heroMenu.open = false)}
/>
