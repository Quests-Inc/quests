import { expect, mock, test } from 'bun:test'

import { clearQuests, questCatalog, setQuests } from '@/entities/quest/model/catalog.svelte.ts'
import type { QuestRead } from '@/shared/api/journal.gen'

const calls: unknown[][] = []
let failQuest = false
const realQuests = await import('@/shared/api/quests.ts')

mock.module('@/shared/api/quests.ts', () => ({
  ...realQuests,
  updateQuest: async (id: number, body: { description?: string }) => {
    calls.push(['quest', id, body])
    if (failQuest) throw new Error('нет связи')
    return { id, title: 'к', description: body.description ?? '', steps: [] }
  },
  updateQuestStep: async (questId: number, stepId: number, body: { description?: string }) => {
    calls.push(['step', questId, stepId, body])
    return {
      id: questId,
      title: 'к',
      description: '',
      steps: [{ id: stepId, title: 'ш', description: body.description ?? '' }],
    }
  },
  updateQuestline: async (id: number, body: { description?: string }) => {
    calls.push(['line', id, body])
    return { id, title: 'л', description: body.description ?? '' }
  },
}))

const { commitQuestDescription, commitQuestlineDescription, commitStepDescription } =
  await import('@/features/inline-prose/model/commit.ts')
const { growTextarea } = await import('@/shared/lib/autoGrow.ts')

const quest = (description: string, stepDescription = 'старое') =>
  ({
    id: 1,
    title: 'к',
    description,
    steps: [{ id: 5, title: 'ш', description: stepDescription }],
  }) as QuestRead

test('growTextarea растягивает поле по тексту и не сбрасывает прокрутку', () => {
  const scroller = document.createElement('div')
  const ta = document.createElement('textarea')
  scroller.append(ta)
  document.body.append(scroller)
  scroller.scrollTop = 40
  Object.defineProperty(ta, 'scrollHeight', { configurable: true, get: () => 120 })
  growTextarea(ta, scroller)
  expect(ta.style.height).toBe('120px')
  expect(scroller.scrollTop).toBe(40)
  growTextarea(null)
  scroller.remove()
})

test('описание квеста и шага сразу видно и остаётся после ответа сервера', async () => {
  setQuests([quest('было')])
  calls.length = 0
  failQuest = false
  await commitQuestDescription(1, 'стало')
  expect(calls[0]).toEqual(['quest', 1, { description: 'стало' }])
  expect(questCatalog.list[0].description).toBe('стало')

  setQuests([quest('стало')])
  await commitStepDescription(1, 5, 'новое', questCatalog.list[0].steps)
  expect(calls[1]).toEqual(['step', 1, 5, { description: 'новое' }])
  expect(questCatalog.list[0].steps[0].description).toBe('новое')

  const line = await commitQuestlineDescription(3, 'линия')
  expect(line).toMatchObject({ id: 3, description: 'линия' })
  clearQuests()
})

test('ошибка сохранения снимает правку и пробрасывается', async () => {
  setQuests([quest('было')])
  failQuest = true
  await expect(commitQuestDescription(1, 'черновик')).rejects.toThrow('нет связи')
  expect(questCatalog.list[0].description).toBe('было')
  failQuest = false
  clearQuests()
})
