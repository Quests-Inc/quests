import { expect, mock, test } from 'bun:test'

const questCalls: { status?: string; ids?: number[] }[] = []
mock.module('@/shared/api/quests.ts', () => ({
  listQuests: async (params: { status?: string; ids?: number[] }) => {
    questCalls.push(params)
    if (params.ids) return params.ids.map((id) => ({ id, status: 'completed', title: 'закрыт' }))
    return [{ id: 1, status: params.status === 'failed' ? 'failed' : 'active', title: 'открыт', failure_inbox: true }]
  },
  countQuests: async () => ({ total: 4 }),
}))
mock.module('@/shared/api/notes.ts', () => ({
  listNotes: async () => [{ id: 7, title: 'Заметка' }],
}))
mock.module('@/shared/api/attachments.ts', () => ({
  listAllAttachments: async () => ({ quest: { '1': [] } }),
}))

const { refreshQuests, questHold, resetQuestCache, questWatch } =
  await import('@/entities/quest/model/loadQuests.svelte.ts')
const { ensureAllNotes, noteHold, resetNoteCache, watchNoteIds } =
  await import('@/entities/note/model/loadNotes.svelte.ts')
const { ensureAllAttachments, attachmentHold, resetAttachmentCache } =
  await import('@/entities/attachment/model/loadAttachments.svelte.ts')
// app/model/contentWatch.svelte.ts зовёт те же загрузчики, когда открыта карта или вкладка заметок.

test('старт журнала берёт открытые квесты и число замороженных', async () => {
  resetQuestCache()
  questCalls.length = 0
  await refreshQuests(null)
  expect(questCalls.map((c) => c.status).sort()).toEqual(['active,in_progress,expired', 'failed'])
  expect(questHold.frozenCount).toBe(4)
  expect(questHold.frozenLoaded).toBe(false)
})

test('закрытый квест по ссылке догружается отдельно', async () => {
  resetQuestCache()
  await refreshQuests(9)
  const { questCatalog } = await import('@/entities/quest/model/catalog.svelte.ts')
  expect(questCatalog.list.some((q) => q.id === 9)).toBe(true)
})

test('заметки и вложения грузятся один раз, карта просит закрытые квесты', async () => {
  resetNoteCache()
  resetAttachmentCache()
  await ensureAllNotes()
  await ensureAllNotes()
  expect(noteHold.complete).toBe(true)
  watchNoteIds([7])
  await ensureAllAttachments()
  await ensureAllAttachments()
  expect(attachmentHold.ready).toBe(true)
  questWatch('browse', [{ key: 'completed', status: 'completed' }])
})
