import { OPEN_STATUSES, questTimer } from '@/entities/quest'
import { ago, formatLocal } from '@/shared/lib/time.ts'

/** The fields of QuestRead the empty-state quick cards need. */
type CardQuest = {
  id: number
  title: string
  status: string
  pinned?: boolean
  deadline_at?: string | null
  updated_at?: string | null
  questline_icon?: string | null
  questline_icon_url?: string | null
  questline_color?: string | null
  category_color?: string | null
}

export type QuestCard = {
  id: number
  title: string
  icon: string | null
  iconUrl: string | null
  color: string | null
  meta: string
}

function cardOf(q: CardQuest, meta: string): QuestCard {
  return {
    id: q.id,
    title: q.title,
    icon: q.questline_icon || null,
    iconUrl: q.questline_icon_url || null,
    color: q.questline_color || q.category_color || null,
    meta,
  }
}

/** Quick cards under «Выберите квест слева»: nearest deadlines first, pinned on top. */
export function upcomingQuestCards(quests: CardQuest[], nowMs: number, limit = 6): QuestCard[] {
  const pool = quests.filter((q) => OPEN_STATUSES.has(q.status) && q.deadline_at)
  pool.sort((a, b) => {
    if (a.pinned !== b.pinned) return a.pinned ? -1 : 1
    const da = a.deadline_at || ''
    const db = b.deadline_at || ''
    if (da !== db) return da < db ? -1 : 1
    return (a.id || 0) - (b.id || 0)
  })
  return pool.slice(0, limit).map((q) => {
    const t = questTimer(q, nowMs)
    return cardOf(q, t ? t.label : formatLocal(q.deadline_at, { year: undefined }))
  })
}

/** Quick cards: most recently touched quests first. */
export function recentQuestCards(quests: CardQuest[], nowMs: number, limit = 6): QuestCard[] {
  return [...quests]
    .sort((a, b) =>
      (a.updated_at || '') < (b.updated_at || '') ? 1 : a.updated_at === b.updated_at ? (a.id || 0) - (b.id || 0) : -1
    )
    .slice(0, limit)
    .map((q) => cardOf(q, ago(q.updated_at, nowMs)))
}
