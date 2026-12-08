// Быстрые действия над квестом из меню и шапки: статус, отложить, значимость, выполнено, выгрузка.
// Карточка меняется сразу. Запросы одного квеста идут очередью: сервер читает строку и пишет её целиком,
// параллельные правки затирали бы друг друга. Разные квесты друг друга не ждут.
import {
  downloadQuestMarkdown,
  downloadQuestPdf,
  downloadQuestPdfSimple,
  dropQuestPatch,
  pushQuestPatch,
  questCatalog,
} from '@/entities/quest'
import type { QuestRead } from '@/shared/api/journal.gen'
import { QUEST_SIGNIFICANCES } from '@/shared/api/questConsts.ts'
import { localTimeZone } from '@/shared/lib/time.ts'
import { statusToastLabel, toast, toastDone, toastProgress } from '@/shared/lib/toasts.svelte.ts'

type Quest = { id: number; status?: string; significance?: string; pinned?: boolean; questline_id?: number | null }
type QuestFull = Quest & Record<string, unknown>

/** Что отправить, чтобы отложить квест: снова активен, срок через `minutes`, окно такой же длины (не короче минуты). */
export function postponePatch(minutes: number, now = Date.now()) {
  const secs = Math.max(60, Math.round(Number(minutes) * 60))
  return { status: 'active', deadline_at: new Date(now + secs * 1000).toISOString(), duration_seconds: secs }
}

export function createQuestActions(deps: {
  updateQuest: (id: number, patch: Record<string, unknown>) => Promise<QuestFull>
  ackFailure?: (id: number) => Promise<QuestFull>
  /** Положить ответ сервера в список; `select: false` — не переключать выбранный квест. */
  applyQuest: (quest: QuestFull, opts?: { select?: boolean }) => void
  setError: (message: string) => void
  refLabels: () => Record<string, string>
}) {
  let pdfBusy = false
  const tails = new Map<number, Promise<unknown>>()

  function enqueue(id: number, task: () => Promise<unknown>) {
    const prev = tails.get(id) ?? Promise.resolve()
    const next = prev.then(task, task)
    tails.set(id, next)
    void next.finally(() => {
      if (tails.get(id) === next) tails.delete(id)
    })
    return next
  }

  function shown<K extends keyof Quest>(id: number, key: K, fallback: Quest[K]) {
    const quest = questCatalog.list.find((item) => item.id === id)
    const value = quest?.[key as keyof QuestRead]
    return (value ?? fallback) as Quest[K]
  }

  function runPatch(
    quest: Quest,
    patch: Record<string, unknown>,
    opts: { select?: boolean } | undefined,
    done: () => void
  ) {
    deps.setError('')
    const token = pushQuestPatch(quest.id, patch as Partial<QuestRead>)
    return enqueue(quest.id, async () => {
      try {
        const saved = await deps.updateQuest(quest.id, patch)
        dropQuestPatch(quest.id, token)
        deps.applyQuest(saved, opts)
        done()
      } catch (e) {
        dropQuestPatch(quest.id, token)
        const message = (e as Error)?.message || String(e)
        deps.setError(message)
        toast(message, { kind: 'error' })
      }
    })
  }

  /** Одно и то же действие над группой: карточки меняются сразу, один тост на всех. */
  async function many(
    quests: Quest[],
    patchOf: (q: Quest) => Record<string, unknown> | null,
    text: (n: number) => string
  ) {
    const jobs: Promise<boolean>[] = []
    for (const q of quests) {
      const patch = patchOf(q)
      if (!patch) continue
      const token = pushQuestPatch(q.id, patch as Partial<QuestRead>)
      jobs.push(
        enqueue(q.id, async () => {
          try {
            const saved = await deps.updateQuest(q.id, patch)
            dropQuestPatch(q.id, token)
            deps.applyQuest(saved, { select: false })
            return true
          } catch {
            dropQuestPatch(q.id, token)
            return false
          }
        }) as Promise<boolean>
      )
    }
    if (!jobs.length) return
    const results = await Promise.all(jobs)
    const done = results.filter(Boolean).length
    const failed = results.length - done
    if (failed) toast(`${text(done)}, не удалось: ${failed}`, { kind: 'error' })
    else if (done) toast(text(done), { kind: 'success' })
  }

  return {
    get busy() {
      return false
    },
    patchStatusMany: (quests: Quest[], status: string) =>
      many(
        quests,
        (q) => (q.status === status ? null : { status }),
        (n) => `Статус: ${statusToastLabel(status)} (${n})`
      ),
    postponeMany: (quests: Quest[], minutes: number) =>
      many(
        quests,
        () => postponePatch(minutes),
        (n) => `Отложено на ${minutes} мин (${n})`
      ),
    patchSignificanceMany: (quests: Quest[], significance: string) =>
      many(
        quests,
        (q) => (significance === (q.significance || 'common') ? null : { significance }),
        (n) => `Значимость: ${QUEST_SIGNIFICANCES.find((s) => s.id === significance)?.label || significance} (${n})`
      ),
    pinMany: (quests: Quest[], value: boolean) =>
      many(
        quests,
        (q) => (Boolean(q.pinned) === value ? null : { pinned: value }),
        (n) => `${value ? 'Закреплено' : 'Закреп снят'} (${n})`
      ),
    moveMany: (quests: Quest[], questlineId: number | null) =>
      many(
        quests,
        (q) => ((q.questline_id ?? null) === questlineId ? null : { questline_id: questlineId }),
        (n) => `Перенесено (${n})`
      ),
    async pin(quest: Quest, value: boolean) {
      if (!quest || Boolean(shown(quest.id, 'pinned', quest.pinned)) === value) return
      await runPatch(quest, { pinned: value }, { select: false }, () =>
        toast(value ? 'Закреплён' : 'Закреп снят', { kind: 'success' })
      )
    },
    async patchStatus(quest: Quest, status: string) {
      if (!quest || shown(quest.id, 'status', quest.status) === status) return
      await runPatch(quest, { status }, undefined, () =>
        toast(`Статус: ${statusToastLabel(status)}`, { kind: 'success' })
      )
    },
    async ackFailure(quest: Quest) {
      if (!quest || !deps.ackFailure) return
      deps.setError('')
      await enqueue(quest.id, async () => {
        try {
          deps.applyQuest(await deps.ackFailure!(quest.id), { select: false })
          toast('Скрыт из провалов', { kind: 'success' })
        } catch (e) {
          const message = (e as Error)?.message || String(e)
          deps.setError(message)
          toast(message, { kind: 'error' })
        }
      })
    },
    async postpone(quest: Quest, minutes: number) {
      if (!quest) return
      await runPatch(quest, postponePatch(minutes), undefined, () =>
        toast(`Отложен на ${minutes} мин`, { kind: 'success' })
      )
    },
    async patchSignificance(quest: Quest, significance: string) {
      if (!quest || significance === (shown(quest.id, 'significance', quest.significance) || 'common')) return
      const label = QUEST_SIGNIFICANCES.find((s) => s.id === significance)?.label || significance
      await runPatch(quest, { significance }, undefined, () => toast(`Значимость: ${label}`, { kind: 'success' }))
    },
    async toggleCompleted(quest: Quest | null) {
      if (!quest) return
      const next = shown(quest.id, 'status', quest.status) === 'completed' ? 'active' : 'completed'
      await runPatch(quest, { status: next }, { select: false }, () => {
        toast(next === 'completed' ? 'Отмечен выполненным' : 'Снова активен', { kind: 'success' })
      })
    },
    /** mode: 'md' | 'rich' | 'simple' */
    async exportQuest(quest: QuestFull, mode: string) {
      if (!quest || pdfBusy) return
      if (mode === 'md') {
        await downloadQuestMarkdown(quest)
        toast('Markdown сохранён', { kind: 'success' })
        return
      }
      pdfBusy = true
      const tid = 'pdf-quest'
      if (mode !== 'settings') toastProgress(tid, 'Генерация PDF…')
      try {
        if (mode === 'simple') await downloadQuestPdfSimple(quest)
        else {
          const saved = await downloadQuestPdf(quest, {
            labels: deps.refLabels(),
            tzLabel: localTimeZone(),
            configure: mode === 'settings',
          })
          if (saved === false) {
            toastDone(tid, 'Экспорт отменён')
            return
          }
        }
        toastDone(tid, 'PDF сохранён')
      } catch (e) {
        console.error(e)
        toastDone(tid, (e as Error)?.message || 'Не удалось сохранить PDF', 'error')
      } finally {
        pdfBusy = false
      }
    },
  }
}
