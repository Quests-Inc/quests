// Выделение нескольких элементов в списке: Ctrl/Cmd — добавить или убрать, Shift — диапазон.
// Порядок строк приходит из списка в момент клика (что реально видно: свёрнутые группы не считаются).

/** Все квесты между `from` и `to` включительно по порядку `order`; если одного из них нет в списке — только `to`. */
export function pickRange(order: number[], from: number, to: number): number[] {
  const a = order.indexOf(from)
  const b = order.indexOf(to)
  if (a === -1 || b === -1) return [to]
  return order.slice(Math.min(a, b), Math.max(a, b) + 1)
}

type Mods = { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean }

export function createMultiSelect() {
  let picked = $state<Set<number>>(new Set())
  let anchor: number | null = null

  function set(next: Iterable<number>) {
    picked = new Set(next)
  }

  return {
    get picked() {
      return picked
    },
    get size() {
      return picked.size
    },
    get list() {
      return [...picked]
    },
    has: (id: number) => picked.has(id),
    clear() {
      if (picked.size) picked = new Set()
      anchor = null
    },
    /** Ctrl+A: выбрать все видимые; повторно, когда выбраны ровно они, — снять. */
    selectAll(ids: number[]) {
      if (ids.length && picked.size === ids.length && ids.every((id) => picked.has(id))) this.clear()
      else {
        set(ids)
        anchor = null
      }
    },
    /** Только существующие квесты (после перезагрузки списка или удаления). */
    prune(exists: (id: number) => boolean) {
      const keep = [...picked].filter(exists)
      if (keep.length !== picked.size) set(keep)
      if (anchor != null && !picked.has(anchor)) anchor = null
    },
    /**
     * Клик по строке. `true` — клик ушёл в выделение (квест не открывать), `false` — обычный клик:
     * выделение сброшено, строку открывает вызывающий.
     */
    click(e: Mods, id: number, order: number[]): boolean {
      const additive = !!(e.ctrlKey || e.metaKey)
      if (e.shiftKey) {
        const from = anchor != null && picked.has(anchor) ? anchor : id
        const range = pickRange(order, from, id)
        if (anchor == null) anchor = from
        set(additive ? [...picked, ...range] : range)
        return true
      }
      if (additive) {
        const next = new Set(picked)
        if (next.has(id)) next.delete(id)
        else next.add(id)
        picked = next
        if (next.has(id)) anchor = id
        else if (anchor === id) anchor = null
        return true
      }
      this.clear()
      return false
    },
    /** На кого действует меню, открытое на квесте `id`: на всю группу, если он в ней, иначе на него одного. */
    targets(id: number): number[] {
      return picked.size > 1 && picked.has(id) ? [...picked] : [id]
    },
  }
}
