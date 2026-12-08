// Общий список заметок. Оболочка пишет его после загрузки; журнал, карта, заметки и вложения читают отсюда.
// Как у квестов: экран сразу показывает правку и удаление, а повторная загрузка не откатывает их.
import type { NoteListItem } from '@/shared/api/knowledge_http.gen'

export const noteCatalog = $state({ list: [] as NoteListItem[] })

type NotePatch = Partial<NoteListItem>

let serverList: NoteListItem[] = []
const hidden = new Map<number, 'pending' | 'confirmed'>()
const layers = new Map<number, { token: number; patch: NotePatch }[]>()
let tokenSeq = 1

function publish() {
  const list: NoteListItem[] = []
  for (const note of serverList) {
    if (hidden.has(note.id)) continue
    const stack = layers.get(note.id)
    list.push(stack?.length ? Object.assign({}, note, ...stack.map((layer) => layer.patch)) : note)
  }
  noteCatalog.list = list
}

/** Список как его отдал сервер, без местных правок. */
export function serverNotes(): NoteListItem[] {
  return serverList
}

export function setNotes(list: NoteListItem[]) {
  serverList = list
  for (const [id, state] of hidden) {
    if (state === 'confirmed' && !list.some((note) => note.id === id)) hidden.delete(id)
  }
  publish()
}

export function clearNotes() {
  serverList = []
  hidden.clear()
  layers.clear()
  noteCatalog.list = []
}

export function hideNote(id: number) {
  if (!serverList.some((note) => note.id === id)) return false
  hidden.set(id, 'pending')
  layers.delete(id)
  publish()
  return true
}

export function confirmNoteHidden(id: number) {
  if (!hidden.has(id) && !serverList.some((note) => note.id === id)) return
  hidden.set(id, 'confirmed')
  layers.delete(id)
  publish()
}

export function showNote(id: number) {
  if (!hidden.delete(id)) return
  publish()
}

export function pushNotePatch(id: number, patch: NotePatch) {
  const token = tokenSeq++
  const stack = layers.get(id) ?? []
  stack.push({ token, patch })
  layers.set(id, stack)
  publish()
  return token
}

export function dropNotePatch(id: number, token: number) {
  const stack = layers.get(id)
  if (!stack) return
  const next = stack.filter((layer) => layer.token !== token)
  if (next.length) layers.set(id, next)
  else layers.delete(id)
  publish()
}

/** Снять все местные правки этих заметок — после того как свежий список уже их содержит. */
export function clearNotePatches(ids: number[]) {
  let changed = false
  for (const id of ids) if (layers.delete(id)) changed = true
  if (changed) publish()
}
