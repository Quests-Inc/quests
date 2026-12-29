<script lang="ts">
  import { tick } from 'svelte'
  import { toast, toastDone, toastProgress } from '@/shared/lib/toasts.svelte.ts'
  import { copyText } from '@/shared/lib/clipboard.ts'
  import { syncNoteColumns } from '@/shared/lib/syncNoteColumns.ts'
 import {RepositoriesBlock} from '@/entities/repository'
  import { AttachmentsBlock, attachmentTranscripts, rememberTranscript } from '@/entities/attachment'
  import { ValueTable } from '@/entities/value'
  import { EntityHistory } from '@/entities/history'
  import { NoteCheck, NoteFind } from '@/entities/note'
  import { MentionTextarea } from '@/entities/template'
  import type { NoteEditor } from '../model/noteEditor.svelte.ts'
  import { createVoiceRecorder } from '../model/voiceRecorder.svelte.ts'
  import Icon from '@/shared/ui/Icon.svelte'
  import RefText from '@/shared/ui/RefText.svelte'
  import MarkdownBody from '@/shared/ui/MarkdownBody.svelte'
  import { applyTaskMarks } from '@/shared/lib/markdown.ts'
  import { getNote } from '@/shared/api/notes.ts'
  import { attachmentDownloadUrl } from '@/shared/api/attachments.ts'
  import { transcribeAttachment } from '@/shared/api/stt.ts'
  import { sttSettings } from '@/shared/model/sttSettings.svelte.ts'
  import ContextMenu from '@/shared/ui/ContextMenu.svelte'
  import ModalHead from '@/shared/ui/ModalHead.svelte'
  import ModalShell from '@/shared/ui/ModalShell.svelte'
  import NoteHead from './NoteHead.svelte'
  import NoteEmpty from './NoteEmpty.svelte'
  import NoteLinks from './NoteLinks.svelte'
  import TextDraftBar from './TextDraftBar.svelte'
  import { createTextAssist } from '../model/textAssist.svelte.ts'
  import { applyNoteInsert, insertExisting, noteFiles, noteInsertItems, onPickedNoteFile } from '../model/noteInsertMenu.ts'

  type Ref = { kind: string; id: number; title?: string }
  type Crumb = { id: number | null; title: string }

  let noteValues = $state({} as Record<string, string>)
  let valuesNoteId = $state<number | null>(null)
  let valuesLoading = $state(true)
  let {
    ed,
    selectedId,
    titleEl = $bindable(null),
    editEl = $bindable(null),
    previewEl = $bindable(null),
    findOpen = $bindable(false),
    refsOpen = $bindable(false),
    backlinksOpen = $bindable(false),
    titleReadonly,
    titleEditing = false,
    titleDraft = $bindable(''),
    noteIsOutdated,
    exportBusy,
    crumbs,
    labels = {},
    onRef,
    viewMode,
    viewModes,
    quests = [],
    questlines = [],
    notes = [],
    attachments = [],
    recentIds = [],
    onSelectNote,
    onCreateNote,
    onOpenNoteMenu,
    onTitleDblClick,
    onTitleBlur,
    onTitleKeydown,
    onTogglePin,
    onToggleReadme,
    onTogglePrivate,
    onToggleCategory,
    onToggleOutdated,
    onRevert,
    onSave,
    onExport,
    onDelete,
    onCrumb,
    onParentPicker,
    onViewMode,
    onEditKeydown,
    onStartBodyEdit,
    onChanged,
    onOpenSecrets,
  }: {
    ed: NoteEditor
    selectedId: number | null
    titleEl?: HTMLTextAreaElement | null
    editEl?: HTMLTextAreaElement | null
    previewEl?: HTMLDivElement | null
    findOpen?: boolean
    refsOpen?: boolean
    backlinksOpen?: boolean
    titleReadonly: boolean
    titleEditing?: boolean
    titleDraft?: string
    noteIsOutdated: boolean
    exportBusy: boolean
    crumbs: Crumb[]
    labels?: Record<string, string>
    onRef?: (kind: string, id: number) => void
    viewMode: string
    viewModes: readonly { id: string; label: string }[]
    quests?: { id: number; title?: string }[]
    questlines?: { id: number; title?: string }[]
    notes?: { id: number; title?: string; is_sample?: boolean; color?: string; icon?: string; icon_url?: string; updated_at?: string }[]
    attachments?: { id: number; title?: string; transcript?: string | null }[]
    /** Most recently opened note ids (MRU), for the quick cards on the empty canvas. */
    recentIds?: number[]
    onSelectNote?: (id: number) => void
    onCreateNote?: () => void
    onOpenNoteMenu: (e: MouseEvent, note: { id: number }) => void
    onTitleDblClick: () => void
    onTitleBlur: () => void
    onTitleKeydown: (event: KeyboardEvent) => void
    onTogglePin: () => void
    onToggleReadme: () => void
    onTogglePrivate: () => void
    onToggleCategory: () => void
    onToggleOutdated: () => void
    onRevert: () => void
    onSave: () => void
    onExport: (event: MouseEvent) => void
    onDelete: () => void
    onCrumb: (id: number | null) => void
    onParentPicker: (event: MouseEvent) => void
    onViewMode: (mode: string) => void
    onEditKeydown: (event: KeyboardEvent) => void
    onStartBodyEdit: (event?: MouseEvent) => void
    onChanged: () => void
    onOpenSecrets?: (id: number) => void
  } = $props()
  const samples = $derived(notes.filter((n) => n.is_sample && n.id !== selectedId))
  let samplePick = $state(false)
  let insertMenu = $state<{ x: number; y: number } | null>(null)
  let audioMenu = $state<{ x: number; y: number; id: number } | null>(null)
  const audioMenuItems = $derived.by(() => {
    const id = audioMenu?.id
    if (!id) return []
    const draft = transcripts[id] || ''
    const items: { id: string; label: string; icon?: string; disabled?: boolean }[] = [
      { id: 'recognize', label: draft ? 'Перераспознать' : 'Распознать', icon: 'mic', disabled: !sttSettings.enabled || transcribing.includes(id) },
    ]
    if (draft) items.push({ id: 'copy-tr', label: 'Копировать транскрипт', icon: 'copy' }, { id: 'to-text', label: 'Перенести в текст', icon: 'document' })
    items.push({ id: 'download', label: 'Скачать', icon: 'download' })
    return items
  })
  let savedCaret: { a: number; b: number } | null = null

  function recClock(seconds: number) {
    return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
  }

  let mentionField = $state<{ revealMentions: () => void } | null>(null)

  const linkKinds = [
    ['quest', 'Квест'],
    ['step', 'Шаг'],
    ['questline', 'Квестлайн'],
    ['note', 'Заметка'],
    ['attachment', 'Файл'],
    ['template', 'Шаблон'],
    ['script', 'Скрипт'],
    ['event', 'Событие'],
  ] as const

  async function insertAtCaret(text: string, caretAt?: number) {
    const ta = editEl
    const cur = ed.description || ''
    const a = savedCaret?.a ?? ta?.selectionStart ?? cur.length
    const b = savedCaret?.b ?? ta?.selectionEnd ?? a
    savedCaret = null
    ed.description = cur.slice(0, a) + text + cur.slice(b)
    const pos = a + (caretAt ?? text.length)
    await tick()
    const field = editEl
    field?.focus()
    field?.setSelectionRange(pos, pos)
    mentionField?.revealMentions()
  }

  const rec = createVoiceRecorder({
    selectedId: () => selectedId,
    blocked: () => sampleBlocked() || ed.isPrivate,
    insert: insertAtCaret,
    onChanged,
  })
  const assist = createTextAssist({
    getText: () => ed.description || '',
    setText: (value) => (ed.description = value),
    getEl: () => editEl,
    blocked: () => sampleBlocked() || ed.isPrivate,
    noteId: () => selectedId,
  })
  let fileEl = $state<HTMLInputElement | null>(null)

  function onInsert(id: string) {
    insertMenu = null
    if (applyNoteInsert(id, (text, caret) => void insertAtCaret(text, caret))) return
    const attached = /^rec-att-(\d+)$/.exec(id)
    if (id === 'sum' && savedCaret) void assist.run('sum', savedCaret)
    else if (id === 'facts' && savedCaret) void assist.run('facts', savedCaret)
    else if (id === 'marks' && savedCaret) void assist.run('marks', savedCaret)
    else if (id === 'keys' && savedCaret) void assist.run('keys', savedCaret)
    else if (id === 'code' && savedCaret) void assist.run('code', savedCaret)
    else if (id === 'all' && savedCaret) void assist.run('all', savedCaret)
    else if (id === 'rec-start') rec.recording ? rec.finish() : void rec.start()
    else if (id === 'rec-file') fileEl?.click()
    else if (attached) {
      const row = noteFiles(attachments, selectedId).find((a) => a.id === Number(attached[1]))
      if (row) insertExisting(row, (text) => void insertAtCaret(text))
    }
  }

  async function fillFromSample(id: number) {
    if ((ed.description || '').trim()) return
    samplePick = false
    try {
      const note = await getNote(id)
      ed.description = note.description || ''
      if ((ed.title || '').trim() === 'Новая заметка' && note.title) ed.title = note.title
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), { kind: 'error' })
    }
  }

  /** Recognition results seen this session, by attachment id: the DB copy is the
   * durable truth, this only bridges the moment before the catalog catches up. */
  let transcriptOverrides = $state<Record<number, string>>({})
  let transcribing = $state<number[]>([])
  const transcripts = $derived.by(() => {
    const fromCatalog: Record<number, string> = {}
    for (const a of attachments) {
      if (a.transcript) fromCatalog[a.id] = a.transcript
    }
    return { ...fromCatalog, ...attachmentTranscripts, ...transcriptOverrides }
  })

  /** Copy the draft into the note, after the player. The attachment row keeps the
   * transcript, so the player can still open it. */
  function moveTranscriptToText(id: number) {
    const text = transcripts[id]
    if (!text || !selectedId || sampleBlocked()) return
    const ref = new RegExp(`!\\[[^\\]\\n]*\\]\\(\\s*attachment=${id}\\s*(?:"audio")?\\s*\\)`)
    const cur = ed.description || ''
    if (!ref.test(cur)) {
      toast('Аудио-блок не найден в тексте', { kind: 'error' })
      return
    }
    ed.description = cur.replace(ref, (block, offset) => {
      const rest = cur.slice(offset + block.length)
      if (rest.startsWith(`\n\n${text}`) || rest.startsWith(`\n${text}`)) return block
      return `${block}\n\n${text}`
    })
    onChanged()
  }

  async function recognizeAttachment(id: number) {
    if (!sttSettings.enabled) {
      toast('Распознавание не настроено', { kind: 'error' })
      return
    }
    if (transcribing.includes(id)) return
    transcribing = [...transcribing, id]
    const tid = toastProgress(`stt-${id}`, `Распознаю attachment=${id}`)
    try {
      const text = await transcribeAttachment(id)
      rememberTranscript(id, text)
      transcriptOverrides = { ...transcriptOverrides, [id]: text }
      toastDone(tid, 'Распознано')
    } catch (e) {
      toastDone(tid, e instanceof Error ? e.message : 'Распознавание не удалось', 'error')
    } finally {
      transcribing = transcribing.filter((n) => n !== id)
    }
  }

  function sampleBlocked() {
    if (!ed.detail?.is_sample) return false
    toast(`Заметка «${ed.title}» помечена как образец. Редактирование запрещено`, { kind: 'error' })
    return true
  }

  /** Bake the preview's scratch checkbox ticks into the note text, then save. Marks outside code and math are positional. */
  function saveMarksToText(marks: boolean[]) {
    if (sampleBlocked()) return
    const next = applyTaskMarks(ed.description, marks)
    if (next == null) {
      toast('Текст заметки изменился — отметки не перенесены, обновите превью', { kind: 'error' })
      return
    }
    if (next !== ed.description) ed.description = next
    onSave()
  }
</script>

{#if ed.error}
  <p class="notes__error">{ed.error}</p>
{/if}
{#if selectedId == null}
  <NoteEmpty {notes} {recentIds} {onSelectNote} {onCreateNote} />
{:else if ed.loadedId !== selectedId}
  <section class="notes__loading" aria-busy={ed.loading}>
    <h1><RefText source={notes.find(n => n.id === selectedId)?.title ?? 'Заметка'} {labels} {onRef} /></h1>
    {#if ed.loading}<p role="status">Загрузка заметки…</p>{/if}
  </section>
{:else}
  {#if ed.external}
    <div class="notes__external" role="status">
      <span>Заметку изменили снаружи, а у вас есть несохранённые правки.</span>
      <button type="button" class="notes__external-btn" onclick={() => ed.adoptExternal(selectedId)}>
        Загрузить новую версию
      </button>
      <button type="button" class="notes__external-btn" onclick={() => (ed.external = null)}>
        Оставить мою
      </button>
    </div>
  {/if}
  <NoteHead
    bind:title={() => (titleEditing ? titleDraft : ed.title), (v) => (titleDraft = v)}
    {titleEditing}
    bind:titleEl
    {titleReadonly}
    dirty={ed.dirty}
    pinned={ed.pinned}
    isReadme={ed.isReadme}
    isPrivate={ed.isPrivate}
    isCategory={ed.isCategory}
    isSample={!!ed.detail?.is_sample}
    outdated={noteIsOutdated}
    outdatedReason={ed.detail?.outdated_reason ?? ''}
    saving={ed.saving}
    {exportBusy}
    {crumbs}
    {labels}
    {onRef}
    bind:findOpen
    {viewMode}
    {viewModes}
    onContextMenu={(e) => {
      const n = notes.find((item) => item.id === selectedId)
      if (n) onOpenNoteMenu(e, n)
    }}
    onTitleDblClick={() => { if (!sampleBlocked()) onTitleDblClick() }}
    onTitleBlur={onTitleBlur}
    {onTitleKeydown}
    {onTogglePin}
    {onToggleReadme}
    {onTogglePrivate}
    {onToggleCategory}
    {onToggleOutdated}
    {onRevert}
    {onSave}
    {onExport}
    {onDelete}
    {onCrumb}
    {onParentPicker}
    {onViewMode}
  >
    {#snippet tools()}
      {#if selectedId}
        <button
          type="button"
          class="btn btn--icon"
          class:notes__status-btn--on={rec.recording}
          disabled={rec.recBusy || !!ed.detail?.is_sample && !rec.recording}
          onclick={() => (rec.recording ? rec.finish() : void rec.start())}
          title={rec.recording ? 'Завершить запись' : 'Записать голосом'}
          aria-label={rec.recording ? 'Завершить запись' : 'Записать голосом'}
          aria-pressed={rec.recording}
        >
          <Icon name="mic" />
        </button>
      {/if}
      {#if selectedId && !(ed.isPrivate && !ed.privateRevealed)}
        <ValueTable noteIsSample={!!ed.detail?.is_sample} readonly={!!ed.detail?.is_sample} variant="icon" owner={{ kind: 'note', id: selectedId }} onEffective={(text, load) => {
          noteValues = text
          valuesNoteId = load.id
          valuesLoading = load.state === 'loading'
        }} />
      {/if}
    {/snippet}
  </NoteHead>
  {#if ed.isPrivate && !ed.privateRevealed}
    <div class="notes__private-gate">
      <Icon name="lock" size={20} />
      <p>Приватная заметка — содержимое скрыто от случайного взгляда.</p>
      <button type="button" class="btn" onclick={() => (ed.privateRevealed = true)}>
        Показать
      </button>
    </div>
  {:else}
    {#if rec.recording || rec.recBusy}
      <div class="notes__rec" role="status" class:notes__rec--paused={rec.recPaused}>
        <span class="notes__rec-dot" aria-hidden="true"></span>
        <span class="notes__rec-time">{rec.recBusy ? 'Сохраняю' : rec.recPaused ? `пауза · ${recClock(rec.recSeconds)}` : recClock(rec.recSeconds)}</span>
        {#if rec.recording}
          {#if rec.recPaused}
            <button type="button" onclick={rec.resume}>Продолжить</button>
          {:else}
            <button type="button" onclick={rec.pause}>Пауза</button>
          {/if}
          <button type="button" onclick={rec.finish}>Готово</button>
          <button type="button" onclick={rec.cancel}>Отменить</button>
        {/if}
      </div>
    {/if}
    {#if rec.reviewRec}
      <ModalShell open onClose={rec.discard} labelledby="voice-review-title" closeDisabled={rec.recBusy} maxWidth="26rem">
        <ModalHead id="voice-review-title" title="Запись" icon="play" onClose={rec.discard} closeDisabled={rec.recBusy} />
        <div class="modal__body notes__rec-review">
          <audio src={rec.reviewRec.url} controls></audio>
          <div class="notes__rec-review-actions">
            <button type="button" class="btn btn--ghost" disabled={rec.recBusy} onclick={rec.discard}>Отменить</button>
            <button type="button" class="btn" disabled={rec.recBusy} onclick={() => void rec.keep()}>{rec.recBusy ? 'Сохраняю' : 'Сохранить'}</button>
          </div>
        </div>
      </ModalShell>
    {/if}
    {#if !(ed.description || '').trim() && samples.length && !ed.detail?.is_sample}
      <div class="notes__sample">
        {#if !samplePick}
          <button type="button" onclick={() => (samplePick = true)}>Заполнить из образца</button>
        {:else}
          {#each samples as s (s.id)}
            <button type="button" onclick={() => fillFromSample(s.id)}>{s.title || `Заметка ${s.id}`}</button>
          {/each}
          <button type="button" onclick={() => (samplePick = false)}>Отмена</button>
        {/if}
      </div>
    {/if}
    {#if findOpen}
      <NoteFind noteId={selectedId} container={viewMode === 'raw' ? null : previewEl} dep={ed.description} onClose={() => (findOpen = false)} />
    {/if}
    <div
      onbeforeinput={(e) => { if (sampleBlocked() || assist.hold) e.preventDefault() }}
      class="notes__split"
      use:syncNoteColumns={{ enabled: viewMode === 'combined', source: ed.description }}
      class:notes__split--raw={viewMode === 'raw'}
      class:notes__split--combined={viewMode === 'combined'}
      class:notes__split--formatted={viewMode === 'formatted'}
      class:notes__split--flash={ed.flashing}
    >
      {#if viewMode !== 'formatted'}
        <MentionTextarea
          class="notes__edit"
          host={selectedId ? { kind: 'note', id: selectedId } : undefined}
          placement="inside"
          bind:value={ed.description}
          bind:this={mentionField}
          bind:el={editEl}
          {quests}
          {questlines}
          {notes}
          {attachments}
          rows={16}
          placeholder="Markdown. @название — ссылка. Код и конфиг — в блоках ``` … ```"
          ghost={assist.ghost}
          draft={assist.painting}
          onkeydown={(e) => { if (!assist.onKey(e)) onEditKeydown(e) }}
          oninput={() => assist.schedule()}
          oncontextmenu={(e) => {
            if (ed.detail?.is_sample) return
            // On touch / coarse-pointer devices, keep the native Copy/Paste/Select menu.
            if ((typeof PointerEvent !== 'undefined' && e instanceof PointerEvent && e.pointerType === 'touch') || matchMedia('(pointer: coarse)').matches) return
            e.preventDefault()
            const ta = e.currentTarget
            if (ta instanceof HTMLTextAreaElement) savedCaret = { a: ta.selectionStart ?? 0, b: ta.selectionEnd ?? 0 }
            insertMenu = { x: e.clientX, y: e.clientY }
          }}
        >
          {#if assist.hold && !assist.busy}
            <TextDraftBar
              ta={editEl}
              at={assist.anchor}
              center={viewMode === 'combined'}
              onApply={assist.apply}
              onCancel={assist.cancel}
              onRegen={assist.regen}
            />
          {/if}
        </MentionTextarea>
      {/if}
      {#if viewMode !== 'raw'}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="notes__preview block--prose"
          class:notes__preview--doc={viewMode === 'formatted'}
          bind:this={previewEl}
          ondblclick={(e) => { if (!sampleBlocked()) onStartBodyEdit(e) }}
        >
          <MarkdownBody source={ed.description} {labels} {onRef} values={valuesNoteId === selectedId ? noteValues : {}} valuesLoading={valuesNoteId !== selectedId || valuesLoading} host={selectedId ? { kind: 'note', id: selectedId } : undefined} onSaveMarks={saveMarksToText} onAudioMenu={(id, point) => (audioMenu = { id, ...point })} {transcripts} {transcribing} />
        </div>
      {/if}
    </div>
  {/if}
  <NoteLinks
    refs={(ed.detail?.refs ?? []) as Ref[]}
    backlinks={(ed.detail?.backlinks ?? []) as Ref[]}
    bind:refsOpen
    bind:backlinksOpen
    {onRef}
  />
  {#if selectedId}
    <div class="block notes__attach">
      <NoteCheck initialCheck={ed.detail?.check ?? null} noteId={selectedId} {onChanged} onOpenSecrets={() => onOpenSecrets?.(selectedId)} />
    </div>
    <div class="block notes__attach">
      <RepositoriesBlock owner={{kind:'note',id:selectedId}} />
      {#key selectedId}
        <AttachmentsBlock ownerType="note" ownerId={selectedId} onOpenOwner={onRef} />
      {/key}
    </div>
    <div class="block notes__attach">
      <EntityHistory entityType="note" entityId={selectedId} version={ed.detail?.updated_at} />
    </div>
  {/if}
{/if}

<ContextMenu
  open={insertMenu != null}
  x={insertMenu?.x ?? 0}
  y={insertMenu?.y ?? 0}
  items={noteInsertItems({
    selection: !!savedCaret && savedCaret.a !== savedCaret.b,
    recording: rec.recording,
    busy: rec.recBusy,
    ready: !!selectedId,
    files: noteFiles(attachments, selectedId),
    linkKinds,
  })}
  onSelect={onInsert}
  onClose={() => (insertMenu = null)}
/>
<input bind:this={fileEl} type="file" hidden onchange={(e) => void onPickedNoteFile(e, selectedId, sampleBlocked(), (text) => void insertAtCaret(text), onChanged)} />
<ContextMenu
  open={audioMenu != null}
  x={audioMenu?.x ?? 0}
  y={audioMenu?.y ?? 0}
  items={audioMenuItems}
  onSelect={(id) => {
    const attachment = audioMenu?.id
    audioMenu = null
    if (!attachment) return
    if (id === 'recognize') void recognizeAttachment(attachment)
    else if (id === 'copy-tr') void copyText(transcripts[attachment] || '').catch(() => toast('Не скопировано', { kind: 'error' }))
    else if (id === 'to-text') moveTranscriptToText(attachment)
    else if (id === 'download') {
      const link = document.createElement('a')
      link.href = attachmentDownloadUrl('note', selectedId ?? 0, attachment)
      link.download = ''
      link.rel = 'noopener'
      document.body.appendChild(link)
      link.click()
      link.remove()
    }
  }}
  onClose={() => (audioMenu = null)}
/>

<style>
  .notes__loading h1 {
    margin: 0 0 var(--space-3, 0.75rem);
    font-family: var(--font-display, Georgia, serif);
    font-size: clamp(1.35rem, 2.4vw, 1.85rem);
    line-height: 1.15;
    overflow-wrap: anywhere;
  }
  .notes__loading p {
    color: var(--color-fg-muted, #9a9a9a);
  }

  .notes__private-gate {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--space-2, 0.5rem);
    padding: var(--space-5, 2rem) var(--space-3, 0.75rem);
    color: var(--color-fg-muted, #9a9a9a);
    text-align: center;
  }

  .notes__private-gate p {
    margin: 0;
    font-size: 0.9rem;
  }

  .notes__error {
    margin: 0;
    color: var(--color-danger, #b54a3a);
  }

  .notes__external {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.75rem;
    margin: 0;
    padding: 0.4rem 0.6rem;
    border-left: 3px solid var(--color-accent, #c9a227);
    background: color-mix(in srgb, var(--color-accent, #c9a227) 12%, transparent);
    font-size: 0.85rem;
  }

  .notes__external-btn {
    padding: 0;
    border: 0;
    background: none;
    color: var(--color-accent, #c9a227);
    font: inherit;
    text-decoration: underline;
    cursor: pointer;
  }

  .notes__split--flash {
    animation: notes-flash 1.5s ease-out;
  }

  @keyframes notes-flash {
    from {
      background: color-mix(in srgb, var(--color-accent, #c9a227) 22%, transparent);
    }
    to {
      background: transparent;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .notes__split--flash {
      animation: none;
    }
  }

  .notes__rec {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    margin-bottom: 0.4rem;
    color: var(--color-fg);
    font-size: 0.85rem;
  }
  .notes__rec-time {
    font-variant-numeric: tabular-nums;
    min-width: 2.4rem;
  }
  .notes__rec-dot {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: #d24a4a;
    box-shadow: 0 0 0 0 #d24a4a;
    animation: notes-rec 1.2s ease-out infinite;
  }
  .notes__rec button {
    border: 1px solid #d24a4a;
    border-radius: 999px;
    background: transparent;
    color: #d24a4a;
    font: inherit;
    font-size: 0.82rem;
    padding: 0.1rem 0.55rem;
    cursor: pointer;
  }
  .notes__rec button:first-of-type {
    margin-left: auto;
  }
  .notes__rec--paused .notes__rec-dot {
    animation: none;
    background: #9a9a9a;
  }
  @keyframes notes-rec {
    70% { box-shadow: 0 0 0 0.35rem transparent; }
  }
  @media (prefers-reduced-motion: reduce) {
    .notes__rec-dot { animation: none; }
  }
  .notes__rec-review {
    display: grid;
    gap: 0.85rem;
  }
  .notes__rec-review audio {
    display: block;
    width: 100%;
    height: 2.5rem;
  }
  .notes__rec-review-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
  }
  .notes__sample {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin-bottom: 0.4rem;
  }
  .notes__sample button {
    border: 1px solid var(--color-border, #3a3a3a);
    border-radius: 999px;
    background: transparent;
    color: var(--color-fg-muted);
    font: inherit;
    font-size: 0.82rem;
    padding: 0.1rem 0.55rem;
    cursor: pointer;
  }
  .notes__split {
    display: grid;
    gap: 0;
    min-height: 0;
    flex: 0 0 auto;
  }

  .notes__split--combined {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    grid-template-areas: 'edit preview';
    grid-template-rows: minmax(0, 1fr);
    gap: 0 1.1rem;
  }
  .notes__split--combined :global(.mention-field) {
    grid-area: edit;
  }
  .notes__split--combined .notes__preview.block--prose {
    grid-area: preview;
  }

  .notes__split--combined .notes__preview.block--prose { position: sticky; top: calc(-1 * var(--space-5, 1.5rem)); align-self: start; height: calc(100dvh - 3.5rem); scrollbar-width: none; min-height: 0; box-sizing: border-box; overflow: hidden; }

  .notes__split--combined .notes__preview::-webkit-scrollbar { display: none; }

  .notes__split--raw,
  .notes__split--formatted {
    grid-template-columns: minmax(0, 1fr);
  }

  .notes__split--formatted .notes__preview {
    min-height: 0;
    overflow: visible;
  }

  .notes__split :global(textarea.notes__edit) {
    width: 100%;
    min-height: 18rem;
    resize: none;
    overflow: hidden;
    padding: 0.75rem 1rem;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: inherit;
    font-family: var(--font-mono, ui-monospace, monospace);
    font-size: 0.85rem;
    line-height: 1.5;
  }

  .notes__split :global(textarea.notes__edit:focus) {
    outline: none;
  }

  .notes__split :global(.mention-field--inside) {
    min-width: 0;
    border: 1px solid transparent;
    border-radius: var(--pill-radius, 12px);
    background: var(--pill-bg, #0f0f0f);
    box-shadow: var(--pill-shadow, none);
  }

  .notes__split :global(.mention-field--inside:focus-within) {
    border-color: var(--color-accent);
    outline: 2px solid color-mix(in srgb, var(--color-accent) 35%, transparent);
    outline-offset: 2px;
  }

  .notes__preview.block--prose {
    width: 100%;
    margin: 0;
    padding: 0.75rem 1rem;
    overflow: auto;
    min-height: 18rem;
    min-width: 0;
    overflow-wrap: break-word;
  }

  .notes__preview--doc {
    cursor: text;
  }

  .notes__attach {
    margin-top: 0;
    margin-bottom: 0;
    padding-top: var(--space-4, 1rem);
    border-top: 1px solid var(--color-border, #333);
  }

  @media (max-width: 720px) {
    .notes__split--combined .notes__preview.block--prose { position: static; height: auto; overflow: visible; }
    .notes__split--combined {
      grid-template-columns: 1fr;
      gap: 0.85rem;
      background: none;
    }
  }
</style>
