// Прогресс шага: правка числа «выполнено из N» (клик, Enter, Esc, потеря фокуса) и кнопки +1 / −1.
// Число на карточке меняется сразу. Запросы одного квеста идут по очереди, чтобы не затирать друг друга.

type Step = { id: number; title?: string; progress_current?: number; progress_total?: number }
type Quest = { id: number; steps?: Step[] }

/** Квест, которому принадлежит шаг. */
export function questIdOfStep(quests: Quest[], stepId: number): number | null {
  for (const q of quests) if (q.steps?.some((s) => s.id === stepId)) return q.id
  return null
}

/** Шаг и его квест. */
export function stepRef(quests: Quest[], stepId: number): { step: Step; questId: number } | null {
  for (const q of quests) {
    const step = q.steps?.find((s) => s.id === stepId)
    if (step) return { step, questId: q.id }
  }
  return null
}

/** Введённое значение, приведённое к целому в пределах 0…total. */
export function clampProgress(value: unknown, total: unknown): number {
  const max = Math.max(0, Number(total) || 0)
  return Math.max(0, Math.min(max, Math.round(Number(value))))
}

import { dropQuestPatch, pushQuestPatch } from '@/entities/quest'
import type { QuestRead } from '@/shared/api/journal.gen'

export function createStepProgress(deps: {
  quests: () => Quest[]
  selectedQuestId: () => number | null
  updateQuestStep: (questId: number, stepId: number, patch: { progress_current: number }) => Promise<any>
  applyQuest: (quest: any, opts?: { select?: boolean }) => void
  setError: (message: string) => void
}) {
  let busyId = $state<number | null>(null)
  let editId = $state<number | null>(null)
  let editQuestId = $state<number | null>(null)
  let editValue = $state('')
  const tails = new Map<number, Promise<unknown>>()

  function closeEdit() {
    editId = null
    editQuestId = null
  }

  function enqueue(id: number, task: () => Promise<unknown>) {
    const prev = tails.get(id) ?? Promise.resolve()
    const next = prev.then(task, task)
    tails.set(id, next)
    void next.finally(() => {
      if (tails.get(id) === next) tails.delete(id)
    })
    return next
  }

  async function set(step: Step, value: string | number, questId: number | null = null) {
    const qid = questId ?? deps.selectedQuestId()
    if (qid == null) return
    const next = clampProgress(value, step.progress_total)
    if (!Number.isFinite(next) || next === step.progress_current) {
      closeEdit()
      return
    }
    closeEdit()
    deps.setError('')
    const quest = deps.quests().find((item) => item.id === qid)
    const steps = (quest?.steps ?? []).map((item) => (item.id === step.id ? { ...item, progress_current: next } : item))
    const token = pushQuestPatch(qid, { steps } as Partial<QuestRead>)
    await enqueue(qid, async () => {
      try {
        const saved = await deps.updateQuestStep(qid, step.id, { progress_current: next })
        dropQuestPatch(qid, token)
        deps.applyQuest(saved, { select: false })
      } catch (e) {
        dropQuestPatch(qid, token)
        deps.setError((e as Error)?.message || String(e))
      }
    })
  }

  return {
    get busyId() {
      return busyId
    },
    get editId() {
      return editId
    },
    get editValue() {
      return editValue
    },
    set editValue(v: string) {
      editValue = v
    },
    set,
    bump: (step: Step, delta: number, questId: number | null = null) =>
      set(step, (step.progress_current ?? 0) + delta, questId),
    begin(step: Step, questId: number | null = null) {
      editId = step.id
      editQuestId = questId ?? questIdOfStep(deps.quests(), step.id) ?? deps.selectedQuestId()
      editValue = String(step.progress_current)
    },
    cancel: closeEdit,
    onKeydown(event: { key: string; preventDefault: () => void }, step: Step) {
      if (event.key === 'Enter') {
        event.preventDefault()
        void set(step, editValue, editQuestId)
      } else if (event.key === 'Escape') {
        event.preventDefault()
        closeEdit()
      }
    },
    onBlur(step: { id: number } & Step) {
      if (editId !== step.id) return
      void set(step, editValue, editQuestId)
    },
  }
}
