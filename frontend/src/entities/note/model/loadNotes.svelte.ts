// Полный каталог заметок нужен вкладкам заметок, карты и вложений.
// Журнал просит только id, которые видны в открытом квесте и в заголовках списка.
import type { NoteListItem } from '@/shared/api/knowledge_http.gen'
import { listNotes } from '@/shared/api/notes.ts'

import { clearNotes, noteCatalog, setNotes } from './catalog.svelte.ts'

export const noteHold = $state({ complete: false, dirty: false })

const loadedIds = new Set<number>()
let fullFlight: Promise<void> | null = null
let watchedKey = ''

function mergeNotes(rows: NoteListItem[]) {
  const byId = new Map(noteCatalog.list.map((note) => [note.id, note]))
  for (const note of rows) {
    byId.set(note.id, note)
    loadedIds.add(note.id)
  }
  noteCatalog.list = [...byId.values()]
}

async function fetchIds(ids: number[], force: boolean) {
  if (noteHold.complete && !force) return
  const missing = force ? ids : ids.filter((id) => !loadedIds.has(id))
  if (!missing.length) return
  const rows: NoteListItem[] = []
  for (let i = 0; i < missing.length; i += 150) {
    rows.push(...(await listNotes({ catalog: true, ids: missing.slice(i, i + 150) })))
  }
  if (noteHold.complete && !force) return
  const got = new Set(rows.map((note) => note.id))
  for (const id of missing) if (!got.has(id)) loadedIds.add(id)
  mergeNotes(rows)
}

/** Заметки, на которые ссылается текст на экране. Повтор тех же id берётся из кеша. */
export function watchNoteIds(ids: number[]) {
  const unique = [...new Set(ids.filter((id) => id > 0))].sort((a, b) => a - b)
  const key = unique.join(',')
  const dirty = noteHold.dirty
  if (key === watchedKey && !dirty) return
  watchedKey = key
  noteHold.dirty = false
  if (noteHold.complete && !dirty) return
  void fetchIds(unique, dirty)
}

/** Повторная загрузка каталога после правки: кеш полного списка иначе остаётся прежним. */
export function reloadNotes() {
  noteHold.complete = false
  noteHold.dirty = true
  return ensureAllNotes()
}

export async function ensureAllNotes() {
  if (noteHold.complete && !noteHold.dirty) return
  if (fullFlight) return fullFlight
  noteHold.dirty = false
  fullFlight = listNotes({ catalog: true })
    .then((rows) => {
      const list = Array.isArray(rows) ? rows : []
      setNotes(list)
      loadedIds.clear()
      for (const note of list) loadedIds.add(note.id)
      noteHold.complete = true
    })
    .finally(() => {
      fullFlight = null
    })
  return fullFlight
}

export function invalidateNotes() {
  noteHold.complete = false
  noteHold.dirty = true
  loadedIds.clear()
}

export function resetNoteCache() {
  noteHold.complete = false
  noteHold.dirty = false
  loadedIds.clear()
  watchedKey = ''
  fullFlight = null
  clearNotes()
}
