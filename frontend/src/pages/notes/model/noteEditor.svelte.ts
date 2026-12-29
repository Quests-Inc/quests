// Редактор открытой заметки: форма, сохранённая копия, черновик, загрузка, внешние правки и сохранение.
// Страница только показывает поля и зовёт методы; правила «что считается правкой» живут здесь.
import { tick, untrack } from 'svelte'

import {
  clearNoteDraft,
  getNoteDraft,
  type NoteForm,
  noteFormFromRow,
  noteFormsEqual,
  putNoteDraft,
} from '@/entities/note'
import { getNote, updateNote } from '@/shared/api/client.ts'
import type { NoteListItem, NotePayload } from '@/shared/api/knowledge_http.gen.ts'
import { toast } from '@/shared/lib/toasts.svelte.ts'

const EMPTY: NoteForm = {
  title: '',
  description: '',
  parentId: '',
  pinned: false,
  isReadme: false,
  isPrivate: false,
  isCategory: false,
}

/** Opened notes by id, kept while the app lives: coming back to a tab shows the note at once, the server is asked quietly. */
const NOTE_CACHE_MAX = 30
const noteCache = new Map<number, NotePayload>()
function cachePut(row: NotePayload) {
  noteCache.delete(row.id)
  noteCache.set(row.id, row)
  if (noteCache.size > NOTE_CACHE_MAX) noteCache.delete(noteCache.keys().next().value as number)
}

const messageOf = (e: unknown) => (e as { message?: string })?.message || String(e)

export function createNoteEditor(deps: {
  selectedId: () => number | null
  notes: () => NoteListItem[]
  onChanged: () => void
  onMissing?: (id: number) => void
  onAvailable?: (id: number) => void
}) {
  let detail = $state<NotePayload | null>(null)
  let title = $state('')
  let description = $state('')
  let parentId = $state('')
  let pinned = $state(false)
  let isReadme = $state(false)
  let isPrivate = $state(false)
  let isCategory = $state(false)
  let privateRevealed = $state(false)
  let saving = $state(false)
  /** Заметку изменили снаружи (агент, другая вкладка, бот), пока тут есть несохранённые правки:
   * входящая версия ждёт решения пользователя, а не заменяет его текст. */
  let external = $state<NoteForm | null>(null)
  let flashing = $state(false)
  let error = $state('')
  let saved = $state<NoteForm>({ ...EMPTY })
  let loadedId = $state<number | null>(null)
  let loading = $state(false)

  const dirty = $derived(!noteFormsEqual(formDraft(), saved))

  function formDraft(): NoteForm {
    return { title, description, parentId, pinned, isReadme, isPrivate, isCategory }
  }
  function apply(src: NoteForm) {
    title = src.title
    description = src.description
    parentId = src.parentId
    pinned = src.pinned
    isReadme = src.isReadme
    isPrivate = src.isPrivate
    isCategory = src.isCategory
    privateRevealed = false
  }
  function syncDraft(id: number | null) {
    if (id == null) return
    const form = formDraft()
    if (noteFormsEqual(form, saved)) clearNoteDraft(id)
    else putNoteDraft(id, form)
  }

  function revert() {
    external = null
    apply(saved)
    const id = deps.selectedId()
    if (id != null) clearNoteDraft(id)
  }

  // Загрузка выбранной заметки; уходя с неё, запоминаем черновик.
  $effect(() => {
    const id = deps.selectedId()
    untrack(() => {
      if (loadedId != null && loadedId !== id) syncDraft(loadedId)
    })
    error = ''
    external = null
    loading = false
    if (id == null) {
      detail = null
      apply(EMPTY)
      saved = { ...EMPTY }
      loadedId = null
      return
    }
    let cancelled = false
    const show = (row: NotePayload) => {
      detail = row
      const next = noteFormFromRow(row)
      apply({ ...next, ...getNoteDraft(id) })
      saved = next
      loadedId = id
      loading = false
      external = null
      error = ''
    }
    const cached = noteCache.get(id)
    if (cached) untrack(() => show(cached))
    else loading = true
    getNote(id)
      .then((row) => {
        if (cancelled) return
        cachePut(row)
        // Cached copy already shown: replace it only if the server has a newer one and nothing is being typed.
        if (cached && cached.updated_at === row.updated_at) return
        if (cached && loadedId === id && untrack(() => dirty)) {
          detail = row
          saved = noteFormFromRow(row)
          return
        }
        show(row)
        deps.onAvailable?.(id)
      })
      .catch((e) => {
        if (!cancelled && !cached) {
          loading = false
          error = messageOf(e)
          const status = (e as { status?: number }).status
          if (status === 404 || status === 403) deps.onMissing?.(id)
        }
      })
    return () => {
      cancelled = true
      untrack(() => {
        if (loadedId === id) syncDraft(id)
      })
    }
  })

  $effect(() => {
    if (detail) cachePut(detail)
  })

  // Черновик пишется по мере правки.
  $effect(() => {
    const id = deps.selectedId()
    if (id == null || loadedId !== id) return
    const form = formDraft()
    untrack(() => {
      if (noteFormsEqual(form, saved)) clearNoteDraft(id)
      else putNoteDraft(id, form)
    })
  })

  async function flashBody() {
    flashing = false
    await tick()
    flashing = true
    setTimeout(() => (flashing = false), 1500)
  }

  /** Принять текущую версию заметки с сервера как форму. */
  async function adoptExternal(id: number) {
    try {
      const row = await getNote(id)
      if (deps.selectedId() !== id) return
      detail = row
      const next = noteFormFromRow(row)
      apply(next)
      saved = next
      clearNoteDraft(id)
      external = null
      void flashBody()
    } catch (e) {
      error = messageOf(e)
    }
  }

  // Живые обновления: журнал перечитывает список заметок на каждое событие сервера, открытая заметка
  // сравнивается со своей строкой. Более новая и отличающаяся строка — значит, правил кто-то другой.
  $effect(() => {
    const id = loadedId
    const row = id != null ? deps.notes().find((n) => n.id === id) : null
    if (!row || id == null) return
    untrack(() => {
      if (saving) return
      // Список, полученный до нашего сохранения, несёт более старую строку.
      if (detail?.updated_at && row.updated_at && row.updated_at <= detail.updated_at) return
      if (row.description_complete === false) {
        void getNote(id)
          .then((full) => {
            if (
              loadedId !== id ||
              saving ||
              (detail?.updated_at && full.updated_at && full.updated_at <= detail.updated_at)
            )
              return
            const next = noteFormFromRow(full)
            if (noteFormsEqual(next, saved)) return
            if (noteFormsEqual(formDraft(), saved)) {
              detail = full
              saved = next
              apply(next)
            } else external = next
          })
          .catch((e) => {
            error = messageOf(e)
          })
        return
      }
      const next = noteFormFromRow(row)
      if (noteFormsEqual(next, saved)) return
      if (noteFormsEqual(formDraft(), saved)) void adoptExternal(id)
      else external = next
    })
  })

  let saveSeq = 0

  async function save() {
    const id = deps.selectedId()
    if (id == null || loadedId !== id || saving) return
    const t = title.trim()
    if (!t) {
      error = 'Нужен заголовок'
      toast(error, { kind: 'error' })
      return
    }
    const seq = ++saveSeq
    const sent: NoteForm = {
      title: t,
      description,
      pinned,
      isReadme,
      isPrivate,
      isCategory,
      parentId,
    }
    saving = true
    error = ''
    try {
      const row = await updateNote(id, {
        title: sent.title,
        description: sent.description,
        pinned: sent.pinned,
        is_readme: sent.isReadme,
        is_private: sent.isPrivate,
        is_category: sent.isCategory,
        parent_id: sent.parentId === '' ? null : Number(sent.parentId),
      })
      cachePut(row)
      const nextSaved = noteFormFromRow(row)
      const draft = getNoteDraft(id)
      if (!draft || noteFormsEqual({ ...sent, ...draft }, sent)) clearNoteDraft(id)
      deps.onChanged()
      if (deps.selectedId() !== id || loadedId !== id) {
        return
      }
      detail = row
      saved = nextSaved
      if (title.trim() === sent.title) title = nextSaved.title
      if (description === sent.description) description = nextSaved.description
      if (pinned === sent.pinned) pinned = nextSaved.pinned
      if (isReadme === sent.isReadme) isReadme = nextSaved.isReadme
      if (isPrivate === sent.isPrivate) isPrivate = nextSaved.isPrivate
      if (isCategory === sent.isCategory) isCategory = nextSaved.isCategory
      if (parentId === sent.parentId) parentId = nextSaved.parentId
      if (noteFormsEqual(formDraft(), saved)) clearNoteDraft(id)
      external = null
      toast('Сохранено', { kind: 'success', ttl: 1400 })
    } catch (e) {
      if (deps.selectedId() === id && loadedId === id) {
        error = messageOf(e)
        toast(error, { kind: 'error' })
      }
    } finally {
      if (saveSeq === seq) saving = false
    }
  }

  /** Заголовок сохраняется отдельно от описания: по blur/Enter. */
  async function commitTitle(next: string = title) {
    const id = deps.selectedId()
    if (id == null || loadedId !== id) return
    const t = next.trim()
    if (!t || t === saved.title) {
      title = saved.title
      return
    }
    try {
      const row = await updateNote(id, { title: t })
      cachePut(row)
      deps.onChanged()
      if (deps.selectedId() !== id || loadedId !== id) {
        return
      }
      detail = row
      saved = { ...saved, title: t }
      if (title.trim() === t) title = t
    } catch (e) {
      if (deps.selectedId() === id && loadedId === id) {
        error = messageOf(e)
        toast(error, { kind: 'error' })
      }
    }
  }

  /**
   * Быстрое сохранение одного поля (из дерева или меню): если заметка открыта, форма и сохранённая копия
   * получают значение, а правка поля в черновике сохраняется. Нетронутое поле формы заменяется значением,
   * тронутое — остаётся, если `keepEdited`.
   */
  function patched(id: number, row: NotePayload, patch: Partial<NoteForm>, keepEdited = false) {
    if (id !== deps.selectedId()) return
    const untouched = (Object.keys(patch) as (keyof NoteForm)[]).every((k) => form()[k] === saved[k])
    saved = { ...saved, ...patch }
    if (!keepEdited || untouched) Object.assign(fields, patch)
    detail = row
    const draft = getNoteDraft(id)
    if (draft) putNoteDraft(id, { ...draft, ...patch })
  }
  const form = formDraft
  const fields = {
    set title(v: string) {
      title = v
    },
    set parentId(v: string) {
      parentId = v
    },
    set pinned(v: boolean) {
      pinned = v
    },
    set isReadme(v: boolean) {
      isReadme = v
    },
    set isPrivate(v: boolean) {
      isPrivate = v
    },
    set isCategory(v: boolean) {
      isCategory = v
    },
  }

  return {
    get title() {
      return title
    },
    set title(v: string) {
      title = v
    },
    get description() {
      return description
    },
    set description(v: string) {
      description = v
    },
    get parentId() {
      return parentId
    },
    get pinned() {
      return pinned
    },
    get isReadme() {
      return isReadme
    },
    get isPrivate() {
      return isPrivate
    },
    get isCategory() {
      return isCategory
    },
    get privateRevealed() {
      return privateRevealed
    },
    set privateRevealed(v: boolean) {
      privateRevealed = v
    },
    get saving() {
      return saving
    },
    get external() {
      return external
    },
    set external(v: NoteForm | null) {
      external = v
    },
    get flashing() {
      return flashing
    },
    get error() {
      return error
    },
    set error(v: string) {
      error = v
    },
    get detail() {
      return detail
    },
    set detail(v: NotePayload | null) {
      detail = v
    },
    get saved() {
      return saved
    },
    get loading() {
      return loading
    },
    get loadedId() {
      return loadedId
    },
    get dirty() {
      return dirty
    },
    form,
    revert,
    save,
    commitTitle,
    patched,
    adoptExternal,
  }
}

export type NoteEditor = ReturnType<typeof createNoteEditor>
