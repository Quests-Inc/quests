import { dropQuestPatch, pushQuestPatch, replaceQuest } from '@/entities/quest'
import type { QuestRead } from '@/shared/api/journal.gen'
import { updateQuest, updateQuestline, updateQuestStep } from '@/shared/api/quests.ts'

/** Save a quest description and show it at once. The patch comes off when the server answers. */
export async function commitQuestDescription(id: number, description: string) {
  const token = pushQuestPatch(id, { description })
  try {
    const saved = await updateQuest(id, { description })
    dropQuestPatch(id, token)
    replaceQuest(saved)
    return saved
  } catch (e) {
    dropQuestPatch(id, token)
    throw e
  }
}

/** Rename a quest without touching its description or steps. */
export async function commitQuestTitle(id: number, title: string) {
  const token = pushQuestPatch(id, { title })
  try {
    const saved = await updateQuest(id, { title })
    replaceQuest(saved)
    dropQuestPatch(id, token)
    return saved
  } catch (e) {
    dropQuestPatch(id, token)
    throw e
  }
}

/** Save one step's description. `steps` is the quest's current list — the optimistic patch replaces it whole. */
export async function commitStepDescription(
  questId: number,
  stepId: number,
  description: string,
  steps: QuestRead['steps']
) {
  const next = steps.map((s) => (s.id === stepId ? { ...s, description } : s))
  const token = pushQuestPatch(questId, { steps: next })
  try {
    const saved = await updateQuestStep(questId, stepId, { description })
    dropQuestPatch(questId, token)
    replaceQuest(saved)
    return saved
  } catch (e) {
    dropQuestPatch(questId, token)
    throw e
  }
}

export function commitQuestlineDescription(id: number, description: string) {
  return updateQuestline(id, { description })
}
