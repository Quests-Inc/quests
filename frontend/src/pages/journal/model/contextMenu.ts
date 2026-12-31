// Пункты контекстных меню журнала: квестлайн, квест, шаг.
import { QUEST_SIGNIFICANCES, QUEST_STATUSES, QUEST_STATUS_LABELS } from '@/shared/api/questConsts.ts'

export interface MenuItem {
  entity?: { kind: string; id: number }
  id: string
  label?: string
  /** Имя иконки из Icon.svelte; рисуется слева от подписи. */
  icon?: string
  /** Цвет иконки (css-цвет или var(--…)). */
  color?: string
  sep?: boolean
  danger?: boolean
  checked?: boolean
  disabled?: boolean
  children?: MenuItem[]
  /** Подменю с полем поиска: полный список для запроса. */
  search?: MenuItem[]
}

/** «Без квестлайна» и все линии: цели для переноса группы квестов. */
function moveTargets(lines: { id: number; title: string }[]): MenuItem[] {
  return [
    { id: 'move:none', label: 'Без квестлайна' },
    ...lines.map((l) => ({ id: `move:${l.id}`, entity: { kind: 'questline', id: l.id }, label: l.title })),
  ]
}

const STATUS_ICONS: Record<string, { icon: string; color: string }> = {
  active: { icon: 'play', color: 'var(--color-status-active, #7a9e3a)' },
  in_progress: { icon: 'play', color: 'var(--color-status-in_progress, #5a8a7a)' },
  expired: { icon: 'clock-alert', color: 'var(--color-status-expired, #c47a20)' },
  frozen: { icon: 'pause', color: 'var(--color-status-frozen, #6a7ab8)' },
  completed: { icon: 'check', color: 'var(--color-status-completed, #3a9a7a)' },
  failed: { icon: 'close', color: 'var(--color-status-failed, #b54a3a)' },
  archived: { icon: 'download', color: 'var(--color-status-archived, #9a9a9a)' },
}
const SIG_ICONS: Record<string, { icon: string; color: string }> = {
  insignificant: { icon: 'subtract', color: 'var(--color-sig-insignificant, #9a9a9a)' },
  common: { icon: 'circle', color: 'var(--color-sig-common, #c9a227)' },
  uncommon: { icon: 'target', color: 'var(--color-sig-uncommon, #8ec07c)' },
  epic: { icon: 'star', color: 'var(--color-sig-epic, #d3869b)' },
  legendary: { icon: 'crown', color: 'var(--color-sig-legendary, #fe8019)' },
}

function statusItems(status?: string): MenuItem[] {
  return QUEST_STATUSES.map((s) => ({
    id: `status:${s}`,
    label: QUEST_STATUS_LABELS[s] || s,
    checked: status ? s === status : undefined,
    icon: STATUS_ICONS[s]?.icon,
    color: STATUS_ICONS[s]?.color,
  }))
}

function sigItems(significance?: string): MenuItem[] {
  return QUEST_SIGNIFICANCES.map((s) => ({
    id: `sig:${s.id}`,
    label: s.label,
    checked: significance ? s.id === significance : undefined,
    icon: SIG_ICONS[s.id]?.icon,
    color: SIG_ICONS[s.id]?.color,
  }))
}

type StepMenuLike = {
  id?: number
  status?: string
  done?: boolean
  blocked?: boolean
  progress_current?: number
  progress_total?: number
  depends_on_ids?: number[]
  wait_previous?: boolean
  run_status?: string | null
}

function stepLockedByDependents(steps: StepMenuLike[] | undefined, stepId: number | null): boolean {
  if (!steps?.length || stepId == null) return false
  for (let i = 0; i < steps.length; i++) {
    const s = steps[i]
    if (s.id === stepId) continue
    const deps: number[] =
      s.depends_on_ids && s.depends_on_ids.length > 0
        ? s.depends_on_ids
        : s.wait_previous && i > 0 && steps[i - 1].id != null
          ? [steps[i - 1].id as number]
          : []
    if (!deps.includes(stepId)) continue
    const st = s.status || (s.done ? 'done' : 'pending')
    if (st === 'done' || st === 'skipped' || (s.progress_current ?? 0) > 0 || s.run_status === 'running') {
      return true
    }
  }
  return false
}

export function contextMenuItems({
  kind,
  lineId,
  quest,
  questId,
  stepId,
  step,
  count = 0,
  lines = [],
  allPinned = false,
  exportPresetName,
}: {
  kind: string
  exportPresetName?: string
  lineId: number | null
  quest?: { status?: string; significance?: string; failure_inbox?: boolean; pinned?: boolean; steps?: StepMenuLike[] }
  questId: number | null
  stepId: number | null
  step?: StepMenuLike
  /** сколько квестов в группе (kind === 'quests') */
  count?: number
  /** квестлайны для «Переместить» в меню группы */
  lines?: { id: number; title: string }[]
  /** все квесты группы уже закреплены */
  allPinned?: boolean
}): MenuItem[] {
  if (kind === 'quests') {
    return [
      { id: 'copy-ids', label: `Копировать ссылки (${count})`, icon: 'copy' },
      { id: 'clear-picked', label: 'Снять выделение', icon: 'clear' },
      { id: 'sep-copy', sep: true },
      {
        id: 'status',
        label: 'Изменить статус',
        icon: 'renew',
        children: statusItems(),
      },
      {
        id: 'delay',
        label: 'Отложить',
        icon: 'clock-alert',
        children: [15, 30, 60, 90, 120].map((m) => ({ id: `delay-${m}`, label: `${m} мин` })),
      },
      {
        id: 'sig',
        label: 'Значимость',
        icon: 'flag',
        children: sigItems(),
      },
      { id: 'pin', label: allPinned ? 'Снять закреп' : 'Закрепить', icon: 'pin' },
      {
        id: 'move',
        label: 'Переместить в квестлайн',
        icon: 'arrange',
        children: moveTargets(lines),
        search: moveTargets(lines),
      },
      { id: 'sep-danger', sep: true },
      { id: 'delete-many', label: `Удалить (${count})`, icon: 'delete', danger: true },
    ]
  }
  if (kind === 'line') {
    return [
      { id: 'copy-id', label: `Копировать questline=${lineId}`, icon: 'copy' },
      { id: 'graph', label: 'Открыть на карте', icon: 'map' },
      { id: 'sep-copy', sep: true },
      { id: 'add', label: 'Добавить квест', icon: 'add' },
      { id: 'edit', label: 'Редактировать', icon: 'edit' },
      { id: 'icon', label: 'Иконка', icon: 'image-open' },
      { id: 'secrets', label: 'Окружение', icon: 'key', color: 'var(--color-accent, #c9a227)' },
      { id: 'sep-danger', sep: true },
      { id: 'delete', label: 'Удалить', icon: 'delete', danger: true },
    ]
  }
  if (kind === 'quest') {
    const status = quest?.status
    const significance = quest?.significance || 'common'
    const pinned = Boolean(quest?.pinned)
    const delayChildren: { id: string; label?: string; sep?: boolean; checked?: boolean }[] = [
      { id: 'delay-15', label: '15 мин' },
      { id: 'delay-30', label: '30 мин' },
      { id: 'delay-60', label: '60 мин' },
      { id: 'delay-90', label: '90 мин' },
      { id: 'delay-120', label: '120 мин' },
    ]
    if (status === 'frozen') {
      delayChildren.push({ id: 'sep-undelay', sep: true }, { id: 'status:active', label: 'Вернуть в активные' })
    }
    const items: MenuItem[] = [
      { id: 'copy-id', label: `Копировать quest=${questId}`, icon: 'copy' },
      { id: 'graph', label: 'Открыть на карте', icon: 'map' },
      { id: 'sep-copy', sep: true },
      { id: 'edit', label: 'Редактировать', icon: 'edit' },
      { id: 'to-event', label: 'Сделать событием', icon: 'calendar' },
      { id: 'add-step', label: 'Добавить шаг', icon: 'add' },
      { id: 'pin', label: pinned ? 'Снять закреп' : 'Закрепить', icon: 'pin' },
      { id: 'sep-groups', sep: true },
      {
        id: 'status',
        label: 'Изменить статус',
        icon: 'renew',
        children: statusItems(status),
      },
      { id: 'delay', label: 'Отложить', icon: 'clock-alert', children: delayChildren },
      {
        id: 'sig',
        label: 'Значимость',
        icon: 'flag',
        children: sigItems(significance),
      },
      { id: 'secrets', label: 'Окружение', icon: 'key', color: 'var(--color-accent, #c9a227)' },
      {
        id: 'export',
        label: 'Экспорт',
        icon: 'download',
        children: [
          { id: 'export-md', label: 'Markdown (.md)', icon: 'document', color: '#6a7ab8' },
          {
            id: 'export-pdf',
            label: exportPresetName ? `PDF · ${exportPresetName}` : 'PDF',
            icon: 'file-download',
            color: '#d3869b',
          },
          { id: 'export-pdf-simple', label: 'PDF (просто)', icon: 'file-download', color: '#d3869b' },
          { id: 'export-pdf-settings', label: 'Настроить экспорт…', icon: 'settings' },
        ],
      },
    ]
    if (quest?.failure_inbox) {
      items.push({ id: 'sep-ack', sep: true }, { id: 'ack-failure', label: 'Скрыть из провалов', icon: 'eye-off' })
    }
    items.push({ id: 'sep-danger', sep: true }, { id: 'delete', label: 'Удалить', icon: 'delete', danger: true })
    return items
  }
  if (kind === 'step') {
    const total = Math.max(1, Number(step?.progress_total) || 1)
    const stStatus = step?.status || (step?.done ? 'done' : 'pending')
    const blocked = Boolean(step?.blocked)
    const lockedByChild = stepLockedByDependents(quest?.steps, step?.id ?? stepId)
    const items: MenuItem[] = [
      { id: 'copy-id', label: `Копировать step=${stepId}`, icon: 'copy' },
      { id: 'graph', label: 'Открыть на карте', icon: 'map' },
    ]
    if (stStatus === 'failed') {
      items.push(
        { id: 'sep-done', sep: true },
        { id: 'retry', label: 'Повторить шаг', icon: 'renew', color: 'var(--color-accent, #c9a227)' },
        { id: 'skip', label: 'Пропустить шаг', icon: 'subtract' }
      )
    } else if (stStatus === 'skipped') {
      items.push(
        { id: 'sep-done', sep: true },
        { id: 'retry', label: 'Вернуть в ожидание', icon: 'renew', disabled: lockedByChild }
      )
    } else if (total > 1) {
      items.push(
        {
          id: 'progress',
          label: 'Прогресс',
          icon: 'list',
          children: [
            { id: 'inc', label: '+1', icon: 'add', disabled: blocked },
            { id: 'dec', label: '−1', icon: 'subtract', disabled: stStatus === 'done' && lockedByChild },
            { id: 'sep-done', sep: true },
            { id: 'complete', label: 'Выполнить', icon: 'check', disabled: blocked },
            { id: 'reset', label: 'Обнулить', icon: 'clear', disabled: stStatus === 'done' && lockedByChild },
          ],
        },
        ...(stStatus === 'pending' ? [{ id: 'skip', label: 'Пропустить шаг', icon: 'subtract' }] : [])
      )
    } else {
      items.push({ id: 'sep-done', sep: true })
      if (stStatus === 'done') {
        items.push({ id: 'reset', label: 'Обнулить', icon: 'clear', disabled: lockedByChild })
      } else {
        items.push(
          { id: 'complete', label: 'Выполнить', icon: 'check', disabled: blocked },
          { id: 'skip', label: 'Пропустить шаг', icon: 'subtract' }
        )
      }
    }
    items.push(
      { id: 'sep-edit', sep: true },
      { id: 'edit', label: 'Редактировать', icon: 'edit' },
      { id: 'add-step', label: 'Добавить шаг', icon: 'add' },
      { id: 'secrets', label: 'Окружение', icon: 'key', color: 'var(--color-accent, #c9a227)' },
      { id: 'sep-danger', sep: true },
      { id: 'delete', label: 'Удалить шаг', icon: 'delete', danger: true }
    )
    return items
  }
  return []
}
