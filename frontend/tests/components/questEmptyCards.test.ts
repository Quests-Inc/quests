import { expect, test } from 'bun:test'

import { recentQuestCards, upcomingQuestCards } from '@/widgets/quest-detail/model/emptyCards.ts'

const q = (over: Partial<Parameters<typeof upcomingQuestCards>[0][number]>) => ({
  id: 1,
  title: 'Quest',
  status: 'active',
  ...over,
})

test('upcomingQuestCards sorts pinned first, then by deadline, and keeps only open quests with a deadline', () => {
  const cards = upcomingQuestCards(
    [
      q({ id: 1, deadline_at: '2026-12-02T10:00:00Z' }),
      q({ id: 2, deadline_at: '2026-12-01T10:00:00Z' }),
      q({ id: 3, pinned: true, deadline_at: '2026-12-03T10:00:00Z' }),
      q({ id: 4, status: 'completed', deadline_at: '2026-11-01T10:00:00Z' }),
      q({ id: 5, deadline_at: null }),
    ],
    0
  )
  expect(cards.map((c) => c.id)).toEqual([3, 2, 1])
})

test('recentQuestCards sorts by updated_at desc', () => {
  const cards = recentQuestCards(
    [q({ id: 1, updated_at: '2026-12-01T00:00:00Z' }), q({ id: 2, updated_at: '2026-12-03T00:00:00Z' })],
    0
  )
  expect(cards.map((c) => c.id)).toEqual([2, 1])
})
