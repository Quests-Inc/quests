import { afterEach, expect, mock, test } from 'bun:test'

type Row = { id: number; status: string; title: string; failure_inbox?: boolean }
let rows: Row[] = []
let release: (() => void) | null = null
let delayed = false
let delayedStatus: string | null = null
mock.module('@/shared/api/quests.ts', () => ({
  listQuests: async (params: { status?: string; ids?: number[]; failureInbox?: boolean }) => {
    if ((params.ids && delayed) || params.status === delayedStatus)
      await new Promise<void>((resolve) => {
        release = resolve
      })
    return rows.filter((row) =>
      params.ids
        ? params.ids.includes(row.id)
        : params.status?.split(',').includes(row.status) && (!params.failureInbox || row.failure_inbox)
    )
  },
  countQuests: async () => ({ total: rows.filter((row) => row.status === 'frozen').length }),
}))

const { refreshQuests, resetQuestCache, questWatch } = await import('@/entities/quest/model/loadQuests.svelte.ts')
const { questCatalog } = await import('@/entities/quest/model/catalog.svelte.ts')
afterEach(() => {
  resetQuestCache()
  delayed = false
  delayedStatus = null
  release = null
})
const tick = () => new Promise((resolve) => setTimeout(resolve, 0))

for (const status of ['completed', 'failed', 'archived', 'frozen', 'expired', 'active']) {
  test(`selected quest stays visible throughout refresh to ${status}, until deselected`, async () => {
    rows = [{ id: 1, title: 'selected', status: 'active' }]
    await refreshQuests(1)
    rows = [{ ...rows[0], status }]
    delayed = true
    const refreshing = refreshQuests(1)
    await tick()
    expect(release).not.toBeNull()
    expect(questCatalog.list.map((row) => row.id)).toEqual([1])
    release!()
    await refreshing
    expect(questCatalog.list[0].status).toBe(status)
    delayed = false
    await refreshQuests(null)
    expect(questCatalog.list.some((row) => row.id === 1)).toBe(['active', 'expired'].includes(status))
  })
}

test('moving between loaded slices publishes no intermediate missing card', async () => {
  rows = [{ id: 1, title: 'moving', status: 'active' }]
  questWatch('test', [{ key: 'frozen', status: 'frozen' }])
  await refreshQuests(1)
  rows = [{ ...rows[0], status: 'frozen' }]
  delayed = true
  const refreshing = refreshQuests(1)
  await tick()
  expect(questCatalog.list.map((row) => row.id)).toEqual([1])
  release!()
  await refreshing
  expect(questCatalog.list[0].status).toBe('frozen')
})

test('a deleted selected quest is removed once the refresh confirms deletion', async () => {
  rows = [{ id: 1, title: 'deleted', status: 'active' }]
  await refreshQuests(1)
  rows = []
  await refreshQuests(1)
  expect(questCatalog.list).toEqual([])
})

test('a quest moving between slices stays present even without selection', async () => {
  rows = [{ id: 1, title: 'moving', status: 'active' }]
  questWatch('test', [{ key: 'frozen', status: 'frozen' }])
  await refreshQuests(null)
  rows = [{ ...rows[0], status: 'frozen' }]
  delayedStatus = 'frozen'
  const refreshing = refreshQuests(null)
  await tick()
  expect(release).not.toBeNull()
  expect(questCatalog.list.map((row) => row.id)).toEqual([1])
  release!()
  await refreshing
  expect(questCatalog.list[0].status).toBe('frozen')
})
