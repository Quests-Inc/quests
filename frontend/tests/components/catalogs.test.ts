import { expect, test } from 'bun:test'

import {
  attachmentCatalog,
  clearAttachmentIndex,
  setAttachmentIndex,
} from '@/entities/attachment/model/catalog.svelte.ts'
import {
  clearNotes,
  confirmNoteHidden,
  hideNote,
  noteCatalog,
  pushNotePatch,
  setNotes,
  showNote,
} from '@/entities/note/model/catalog.svelte.ts'
import {
  clearQuests,
  confirmQuestHidden,
  dropQuestPatch,
  hideQuest,
  pushQuestPatch,
  questCatalog,
  replaceQuest,
  serverQuests,
  setQuests,
  showQuest,
} from '@/entities/quest/model/catalog.svelte.ts'

const quest = (id: number, title: string) => ({ id, title }) as never

test('квесты: подмена списка, правка одной карточки, сброс', () => {
  setQuests([quest(1, 'а'), quest(2, 'б')])
  expect(questCatalog.list.map((q) => q.title)).toEqual(['а', 'б'])
  expect(replaceQuest(quest(2, 'было'))).toBe(true)
  expect(questCatalog.list.map((q) => q.title)).toEqual(['а', 'было'])
  expect(replaceQuest(quest(9, 'нет'))).toBe(false)
  expect(questCatalog.list).toHaveLength(2)
  clearQuests()
  expect(questCatalog.list).toEqual([])
})

test('квест прячется сразу и не возвращается устаревшей загрузкой', () => {
  setQuests([quest(1, 'а'), quest(2, 'б')])
  expect(hideQuest(2)).toBe(true)
  expect(questCatalog.list.map((q) => q.id)).toEqual([1])
  setQuests([quest(1, 'а'), quest(2, 'б')])
  expect(questCatalog.list.map((q) => q.id)).toEqual([1])
  confirmQuestHidden(2)
  setQuests([quest(1, 'а')])
  expect(serverQuests().map((q) => q.id)).toEqual([1])
  setQuests([quest(1, 'а'), quest(2, 'б')])
  showQuest(2)
  expect(questCatalog.list.map((q) => q.id)).toEqual([1, 2])
  clearQuests()
})

test('правка квеста лежит поверх ответа сервера, пока её не снимут', () => {
  setQuests([quest(1, 'а')])
  const token = pushQuestPatch(1, { title: 'новое' })
  expect(questCatalog.list[0].title).toBe('новое')
  setQuests([quest(1, 'со сервера')])
  expect(questCatalog.list[0].title).toBe('новое')
  expect(serverQuests()[0].title).toBe('со сервера')
  dropQuestPatch(1, token)
  expect(questCatalog.list[0].title).toBe('со сервера')
  clearQuests()
})

test('заметка прячется и правится так же', () => {
  setNotes([{ id: 3, title: 'н', pinned: false } as never])
  hideNote(3)
  expect(noteCatalog.list).toEqual([])
  setNotes([{ id: 3, title: 'н', pinned: false } as never])
  expect(noteCatalog.list).toEqual([])
  showNote(3)
  pushNotePatch(3, { pinned: true })
  expect(noteCatalog.list[0].pinned).toBe(true)
  confirmNoteHidden(3)
  expect(noteCatalog.list).toEqual([])
  clearNotes()
})

test('заметки и вложения: запись и пустой каталог', () => {
  setNotes([{ id: 3, title: 'н' } as never])
  setAttachmentIndex({ quest: { '1': [] } })
  expect(noteCatalog.list).toHaveLength(1)
  expect(attachmentCatalog.index?.quest?.['1']).toEqual([])
  clearNotes()
  clearAttachmentIndex()
  expect(noteCatalog.list).toEqual([])
  expect(attachmentCatalog.index).toBeNull()
})
