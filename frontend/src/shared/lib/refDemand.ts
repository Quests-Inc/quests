// Спрос на сущности из ссылок: любой текст на экране сообщает, кого упоминает,
// а App догружает этим ссылкам названия, иконки и превью — где бы ссылка ни стояла.
// Обработчик привязывает слой app (он знает про каталоги entities), вызывают общие виджеты.
import { parseRefs } from './refs.ts'

type RefDemandHandler = (refs: { kind: string; id: number }[]) => void

let handler: RefDemandHandler | null = null
let pending = new Map<string, { kind: string; id: number }>()
let flushScheduled = false

/** App привязывает догрузку каталогов (закрытые квесты, заметки). Возвращает отвязку. */
export function bindRefDemand(fn: RefDemandHandler): () => void {
  handler = fn
  return () => {
    if (handler === fn) handler = null
  }
}

/** Виджеты (MarkdownBody, RefText) сообщают ссылки из своего текста. Вызовы за тик сливаются в один. */
export function reportRefs(source: string | null | undefined) {
  if (!source) return
  for (const ref of parseRefs(source)) pending.set(`${ref.kind}:${ref.id}`, ref)
  if (!pending.size || flushScheduled) return
  flushScheduled = true
  queueMicrotask(() => {
    flushScheduled = false
    const refs = [...pending.values()]
    pending = new Map()
    handler?.(refs)
  })
}
