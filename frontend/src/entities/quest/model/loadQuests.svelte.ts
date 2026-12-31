// Журнал держит в памяти только те срезы, которые сейчас на экране.
// Старт: активные и просроченные, проваленные из ящика, число замороженных.
// Глаз, фильтр статуса, календарь и карта добирают свои срезы и кешируют их.
// Ссылки quest=N в любом тексте на экране догружает спрос из shared/lib/refDemand.ts.
import type { QuestRead } from '@/shared/api/journal.gen'
import { countQuests, listQuests } from '@/shared/api/quests.ts'

import { clearQuests, serverQuests, setQuests } from './catalog.svelte.ts'
import { applyQuestSlice } from './questSlices.ts'

export type QuestSlice = { key: string; status?: string; failureInbox?: boolean }

/** Закрытые статусы: их нет на стартовом экране. */
export const REST_QUEST_SLICES: QuestSlice[] = [
  { key: 'completed', status: 'completed' },
  { key: 'archived', status: 'archived' },
  { key: 'frozen', status: 'frozen' },
  { key: 'failed', status: 'failed' },
]

const BOOT: QuestSlice[] = [
  { key: 'open', status: 'active,in_progress,expired' },
  { key: 'failed-inbox', status: 'failed', failureInbox: true },
]

export const questHold = $state({ frozenCount: 0, frozenLoaded: false })

const watchers = new Map<string, QuestSlice[]>()
const loaded = new Map<string, Set<number>>()
const inflight = new Map<string, Promise<void>>()
const idInflight = new Map<number, Promise<void>>()
let chain: Promise<unknown> = Promise.resolve()

function enqueue<T>(fn: () => Promise<T> | T): Promise<T> {
  const run = chain.then(fn, fn)
  chain = run.then(
    (): undefined => undefined,
    (): undefined => undefined
  )
  return run
}

function wanted(): QuestSlice[] {
  const byKey = new Map<string, QuestSlice>()
  for (const slice of BOOT) byKey.set(slice.key, slice)
  for (const list of watchers.values()) for (const slice of list) byKey.set(slice.key, slice)
  return [...byKey.values()]
}

function commit(list: QuestRead[], held: Map<string, Set<number>>) {
  loaded.clear()
  for (const [key, ids] of held) loaded.set(key, ids)
  setQuests(list)
}

async function fetchSlice(slice: QuestSlice, force: boolean) {
  const existing = inflight.get(slice.key)
  if (existing && !force) return existing
  if (!force && loaded.has(slice.key)) return
  if (existing && force) await existing.catch((): undefined => undefined)
  if (!force && loaded.has(slice.key)) return
  const run = (async () => {
    const rows = await listQuests({ status: slice.status, failureInbox: slice.failureInbox })
    await enqueue((): void => {
      const applied = applyQuestSlice(serverQuests(), loaded, slice.key, rows)
      commit(applied.list, applied.held)
      if (slice.key === 'frozen') {
        questHold.frozenLoaded = true
        questHold.frozenCount = rows.length
      }
    })
  })()
  inflight.set(slice.key, run)
  try {
    await run
  } finally {
    if (inflight.get(slice.key) === run) inflight.delete(slice.key)
  }
}

async function refreshFrozenCount() {
  if (wanted().some((slice) => slice.key === 'frozen') && loaded.has('frozen')) {
    questHold.frozenLoaded = true
    questHold.frozenCount = loaded.get('frozen')?.size ?? 0
    return
  }
  const { total } = await countQuests('frozen')
  questHold.frozenCount = total
  questHold.frozenLoaded = false
}

/** Какие дополнительные срезы нужны экрану. Повтор с тем же набором ничего не качает. */
export function questWatch(id: string, slices: QuestSlice[]) {
  const prev = JSON.stringify(watchers.get(id) ?? [])
  if (prev === JSON.stringify(slices)) return
  if (slices.length === 0) watchers.delete(id)
  else watchers.set(id, slices)
  void Promise.all(wanted().map((slice) => fetchSlice(slice, false)))
}

/** Перечитать срезы, которые сейчас кому-то нужны, и число замороженных. */
export async function refreshQuests(selectedId?: number | null) {
  const slices = wanted()
  // Hold the current card before any concurrent watcher can replace its old slice.
  // Release it on the next refresh after selection changes.
  await enqueue((): void => {
    loaded.set('selection', new Set([...(loaded.get('selection') ?? []), ...(selectedId == null ? [] : [selectedId])]))
  })
  await Promise.all([...inflight.values()])
  const [pages, selectedRows] = await Promise.all([
    Promise.all(slices.map((slice) => listQuests({ status: slice.status, failureInbox: slice.failureInbox }))),
    selectedId == null ? Promise.resolve([] as QuestRead[]) : listQuests({ ids: [selectedId] }),
  ])
  await enqueue((): void => {
    let list = serverQuests()
    let held: Map<string, Set<number>> = loaded
    const want = new Set(slices.map((slice) => slice.key))
    const changes: [string, QuestRead[]][] = slices.map((slice, i) => [slice.key, pages[i]])
    changes.push(['selection', selectedRows])
    for (const key of loaded.keys()) {
      if (!want.has(key) && key !== 'selection' && !key.startsWith('ids:')) changes.push([key, []])
    }
    // Register all incoming memberships before dropping outgoing ones: moving
    // between open/frozen/failed/history must never temporarily evict a card.
    held = new Map(held)
    for (const [key, rows] of changes) {
      const ids = new Set(held.get(key) ?? [])
      for (const row of rows) ids.add(row.id)
      held.set(key, ids)
    }
    for (const [key, rows] of changes) {
      const applied = applyQuestSlice(list, held, key, rows)
      list = applied.list
      held = applied.held
      if (!want.has(key) && key !== 'selection' && !key.startsWith('ids:')) held.delete(key)
    }
    if (selectedId != null && !selectedRows.some((row) => row.id === selectedId)) {
      // A deleted/inaccessible selection must not survive via a cached id slice.
      list = list.filter((row) => row.id !== selectedId)
      for (const ids of held.values()) ids.delete(selectedId)
    }
    commit(list, held)
    questHold.frozenLoaded = want.has('frozen')
  })
  await refreshFrozenCount()
}

/** Догрузить карточки, которых ещё нет (поиск, прямая ссылка). Параллельные вызовы делят один запрос на id. */
export async function ensureQuestIds(ids: number[], opts: { force?: boolean } = {}) {
  const unique = [...new Set(ids.filter((id) => id > 0))]
  if (!unique.length) return
  if (opts.force) {
    await Promise.all(unique.map((id) => idInflight.get(id)).filter((p): p is Promise<void> => !!p))
  }
  const need = (opts.force ? unique : unique.filter((id) => !serverQuests().some((quest) => quest.id === id))).filter(
    (id) => !idInflight.has(id)
  )
  const waiting = unique.map((id) => idInflight.get(id)).filter((p): p is Promise<void> => !!p)
  for (let i = 0; i < need.length; i += 100) {
    const batch = need.slice(i, i + 100)
    const run = (async () => {
      const rows: QuestRead[] = await listQuests({ ids: batch })
      const key = `ids:${[...batch].sort((a, b) => a - b).join(',')}`
      await enqueue((): void => {
        const applied = applyQuestSlice(serverQuests(), loaded, key, rows)
        if (opts.force) {
          const got = new Set(rows.map((row) => row.id))
          for (const id of batch) {
            if (got.has(id)) continue
            for (const [sliceKey, sliceIds] of applied.held) {
              if (!sliceIds.has(id)) continue
              const copy = new Set(sliceIds)
              copy.delete(id)
              applied.held.set(sliceKey, copy)
            }
          }
          applied.list = applied.list.filter((quest) => got.has(quest.id) || !batch.includes(quest.id))
        }
        commit(applied.list, applied.held)
      })
    })()
    for (const id of batch) idInflight.set(id, run)
    waiting.push(run)
    void run
      .finally(() => {
        for (const id of batch) if (idInflight.get(id) === run) idInflight.delete(id)
      })
      .catch(() => {})
  }
  await Promise.all(waiting)
}

export function resetQuestCache() {
  loaded.clear()
  watchers.clear()
  inflight.clear()
  idInflight.clear()
  questHold.frozenCount = 0
  questHold.frozenLoaded = false
  clearQuests()
}
