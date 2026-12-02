// Журнал держит в памяти только те срезы, которые сейчас на экране.
// Старт: активные и просроченные, проваленные из ящика, число замороженных.
// Глаз, фильтр статуса, календарь и карта добирают свои срезы и кешируют их.
import type { QuestRead } from '@/shared/api/journal.gen'
import { countQuests, listQuests } from '@/shared/api/quests.ts'

import { clearQuests, questCatalog, setQuests } from './catalog.svelte.ts'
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
  { key: 'open', status: 'active,expired' },
  { key: 'failed-inbox', status: 'failed', failureInbox: true },
]

export const questHold = $state({ frozenCount: 0, frozenLoaded: false })

const watchers = new Map<string, QuestSlice[]>()
const loaded = new Map<string, Set<number>>()
const inflight = new Map<string, Promise<void>>()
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

function heldByWanted(id: number) {
  for (const slice of wanted()) if (loaded.get(slice.key)?.has(id)) return true
  return false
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
      const applied = applyQuestSlice(questCatalog.list, loaded, slice.key, rows)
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
  const want = new Set(wanted().map((slice) => slice.key))
  const drops = [...loaded.keys()].filter((key) => !want.has(key) && !key.startsWith('ids:'))
  if (drops.length) {
    await enqueue((): void => {
      let list = questCatalog.list
      let held: Map<string, Set<number>> = loaded
      for (const key of drops) {
        const applied = applyQuestSlice(list, held, key, [])
        applied.held.delete(key)
        list = applied.list
        held = applied.held
        if (key === 'frozen') questHold.frozenLoaded = false
      }
      commit(list, held)
    })
  }
  await Promise.all(wanted().map((slice) => fetchSlice(slice, true)))
  await refreshFrozenCount()
  if (selectedId != null && !heldByWanted(selectedId)) await ensureQuestIds([selectedId], { force: true })
}

/** Догрузить карточки, которых ещё нет (поиск, прямая ссылка). */
export async function ensureQuestIds(ids: number[], opts: { force?: boolean } = {}) {
  const unique = [...new Set(ids.filter((id) => id > 0))]
  const need = opts.force ? unique : unique.filter((id) => !questCatalog.list.some((quest) => quest.id === id))
  if (!need.length) return
  const rows: QuestRead[] = []
  for (let i = 0; i < need.length; i += 100) {
    rows.push(...(await listQuests({ ids: need.slice(i, i + 100) })))
  }
  const key = `ids:${[...need].sort((a, b) => a - b).join(',')}`
  await enqueue((): void => {
    const applied = applyQuestSlice(questCatalog.list, loaded, key, rows)
    if (opts.force) {
      const got = new Set(rows.map((row) => row.id))
      for (const id of need) {
        if (got.has(id)) continue
        for (const [sliceKey, sliceIds] of applied.held) {
          if (!sliceIds.has(id)) continue
          const copy = new Set(sliceIds)
          copy.delete(id)
          applied.held.set(sliceKey, copy)
        }
      }
      applied.list = applied.list.filter((quest) => got.has(quest.id) || !need.includes(quest.id))
    }
    commit(applied.list, applied.held)
  })
}

export function resetQuestCache() {
  loaded.clear()
  watchers.clear()
  inflight.clear()
  questHold.frozenCount = 0
  questHold.frozenLoaded = false
  clearQuests()
}
