// Контекстные меню карты: по полю, по карточке, по шару вложений, по линии, по выделенным.
import { REF_FROM } from './links.ts'

export interface MenuItem {
  id: string
  label?: string
  /** Имя иконки из Icon.svelte; рисуется слева от подписи. */
  icon?: string
  sep?: boolean
  danger?: boolean
  children?: MenuItem[]
}

type Node = { key: string; type: string; id?: number | string; draft?: boolean; op?: number }

export interface MenuContext {
  node: Node | null
  group: boolean
  cluster?: { folded: boolean; key: string | null } | null
  edge?: { draft?: string; from: string; to: string; kind: string } | null
}

/** Things the map can be centred on. */
export const CENTERABLE = new Set(['quest', 'note', 'questline'])

/** What can be done to a line itself: light up its two ends, and (not for plain ownership of steps and files) change the link. */
export function edgeMenuItems(
  e: { draft?: string; from: string; to: string; kind: string },
  lit?: { from: string; to: string; kind: string } | null
): MenuItem[] {
  if (e.draft === 'remove' || !e.from || !e.to) return []
  const own = ownEdgeItems(e)
  const on = lit != null && lit.from === e.from && lit.to === e.to && lit.kind === e.kind
  return [
    { id: 'edge-light', label: on ? 'Снять подсветку' : 'Подсветить узлы', icon: on ? 'clear' : 'target' },
    ...(own.length ? [{ id: 'sep-edge', sep: true }, ...own] : []),
  ]
}

function ownEdgeItems(e: { draft?: string; from: string; to: string; kind: string }): MenuItem[] {
  if (e.kind === 'reference') return [{ id: 'edge-unref', label: 'Разорвать ссылку', icon: 'close' }]
  if (e.kind === 'dependency' && e.from.startsWith('step:') && e.to.startsWith('step:')) {
    return [{ id: 'edge-nowait', label: 'Не ждать предыдущий шаг', icon: 'clock-alert' }]
  }
  if (e.kind === 'structure' && e.from.startsWith('questline:') && e.to.startsWith('quest:') && !e.to.includes(':t')) {
    return [{ id: 'edge-unline', label: 'Вывести квест из квестлайна', icon: 'close' }]
  }
  if (e.kind === 'structure' && e.from.startsWith('note:') && e.to.startsWith('note:')) {
    return [{ id: 'edge-unparent', label: 'Открепить заметку', icon: 'close' }]
  }
  return []
}

export function graphMenuItems(
  ctx: MenuContext,
  env: {
    selectMode: boolean
    pickedCount: number
    lit?: { from: string; to: string; kind: string } | null
    rootKey?: string
    nodes: Node[]
    expandKeys: string[]
    openTarget: (n: Node) => unknown
    isExtraRoot: (n: Node) => boolean
    ownExpand: (key: string) => unknown[]
    outgoingRefs: (n: Node) => string[]
    childKeys: (n: Node, type: string) => string[]
    parentNote: (n: Node) => string | null
    titleOf: (key: string) => string
  }
): MenuItem[] {
  const n = ctx.node
  if (ctx.group)
    return [
      { id: 'hide-picked', label: `Убрать с карты (${env.pickedCount})`, icon: 'eye-off' },
      { id: 'clear-picked', label: 'Снять выделение', icon: 'clear' },
    ]
  if (ctx.edge) return edgeMenuItems(ctx.edge, env.lit)
  if (ctx.cluster) {
    return [
      ctx.cluster.folded
        ? { id: 'cl-open', label: 'Развернуть', icon: 'fullscreen' }
        : ctx.cluster.key
          ? { id: 'cl-fold', label: 'Свернуть', icon: 'fullscreen-exit' }
          : null,
      { id: 'cl-disband', label: 'Расформировать', icon: 'delete' },
    ].filter((x) => x !== null)
  }
  if (!n) {
    return [
      {
        id: 'create',
        label: 'Создать',
        icon: 'add',
        children: [
          { id: 'new-quest', label: 'Квест', icon: 'target' },
          { id: 'new-note', label: 'Заметку', icon: 'document' },
          { id: 'new-step', label: 'Шаг', icon: 'list' },
          { id: 'new-questline', label: 'Квестлайн', icon: 'scroll' },
        ],
      },
      { id: 'upload', label: 'Загрузить файл…', icon: 'attachment' },
      { id: 'find', label: 'Добавить на карту…', icon: 'search' },
      { id: 'sep-sel', sep: true },
      { id: 'select-mode', label: env.selectMode ? 'Выйти из режима выделения' : 'Режим выделения', icon: 'select' },
      { id: 'fit', label: 'Вписать в экран', icon: 'fit' },
    ]
  }
  const items: MenuItem[] = []
  if (!n.draft) {
    if (['quest', 'note', 'step', 'attachment', 'questline'].includes(n.type) && typeof n.id === 'number')
      items.push({ id: 'copy-ref', label: `Копировать ${n.type}=${n.id}`, icon: 'copy' }, { id: 'sep-ref', sep: true })
    if (env.openTarget(n)) items.push({ id: 'open', label: 'Открыть', icon: 'eye' })
    if (CENTERABLE.has(n.type) && n.key !== env.rootKey)
      items.push({ id: 'center', label: 'Сделать центром', icon: 'target' })
    if (n.key !== env.rootKey)
      items.push({ id: env.isExtraRoot(n) ? 'unroot' : 'hide', label: 'Убрать с карты', icon: 'eye-off' })
    else if (env.nodes.every((x) => x.key === n.key || x.draft))
      items.push({ id: 'hide', label: 'Убрать с карты', icon: 'eye-off' })
  }
  // What can be changed, duplicated, or put into this card.
  const own: MenuItem[] = []
  if (n.type === 'quest' || n.type === 'step' || n.type === 'note' || (n.type === 'questline' && n.draft))
    own.push({ id: 'edit', label: 'Изменить…', icon: 'edit' })
  if (!n.draft && ['quest', 'note', 'step', 'attachment', 'questline'].includes(n.type))
    own.push({ id: 'copy', label: 'Копировать', icon: 'copy' })
  const add: MenuItem[] = []
  if (n.type === 'quest') add.push({ id: 'add-step', label: 'Шаг', icon: 'list' })
  if (n.type === 'quest' || n.type === 'note') add.push({ id: 'add-file', label: 'Вложение…', icon: 'attachment' })
  if (n.type === 'quest' || n.type === 'step' || n.type === 'questline')
    add.push({ id: 'add-note', label: 'Заметку', icon: 'document' })
  if (n.type === 'questline') add.push({ id: 'add-quest-line', label: 'Квест', icon: 'target' })
  if (!n.draft && (n.type === 'quest' || n.type === 'note'))
    add.push({ id: 'new-quest-ref', label: 'Квест со ссылкой сюда', icon: 'target' })
  if (add.length) own.push({ id: 'add', label: 'Добавить', icon: 'add', children: add })
  if (own.length) {
    if (items.length) items.push({ id: 'sep-own', sep: true })
    items.push(...own)
  }
  if (REF_FROM.has(n.type)) {
    if (items.length) items.push({ id: 'sep-link', sep: true })
    items.push({ id: 'link-to', label: 'Добавить ссылку на…', icon: 'filter' })
    items.push({ id: 'link-from', label: 'Отметить как ссылку для…', icon: 'filter' })
    const out = env.outgoingRefs(n)
    if (out.length) {
      items.push({
        id: 'unlink',
        label: 'Убрать ссылку…',
        icon: 'close',
        children: out.map((k) => ({ id: `unlink:${k}`, label: `→ ${env.titleOf(k)}` })),
      })
    }
  }
  // Exploring: bring in what this card is linked to, or take its steps / quests off.
  if (!n.draft) {
    const explore: MenuItem[] = []
    if (env.ownExpand(n.key).length) explore.push({ id: 'collapse', label: 'Свернуть связи', icon: 'subtract' })
    if (!env.expandKeys.includes(n.key)) explore.push({ id: 'expand', label: 'Показать все связи', icon: 'grid' })
    if (n.type === 'quest' && env.childKeys(n, 'step').length)
      explore.push({ id: 'drop-steps', label: 'Убрать шаги', icon: 'eye-off' })
    if (n.type === 'questline' && env.childKeys(n, 'quest').length)
      explore.push({ id: 'drop-quests', label: 'Убрать квесты', icon: 'eye-off' })
    if (items.length) items.push({ id: 'sep-explore', sep: true })
    items.push(...explore)
  }
  if (n.type === 'step') items.push({ id: 'attach', label: 'Прикрепить к квесту…', icon: 'attachment' })
  if (n.type === 'attachment') items.push({ id: 'attach', label: 'Прикрепить к…', icon: 'attachment' })
  if (n.type === 'note') {
    items.push({ id: 'attach', label: 'Прикрепить к заметке…', icon: 'attachment' })
    const up = env.parentNote(n)
    if (up) items.push({ id: 'detach-note', label: `Открепить от «${env.titleOf(up)}»`, icon: 'close' })
  }
  if (n.draft) {
    items.push({ id: 'sep-drop', sep: true })
    items.push({ id: 'drop', label: 'Убрать из черновика', icon: 'delete', danger: true })
  }
  return items
}
