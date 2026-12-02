// Слияние одного среза списка квестов в общий каталог. Срез помнит свои id:
// квест, ушедший из среза (сменил статус, удалён), выпадает, если его не держит другой срез.

export type SliceRow = { id: number }

export function applyQuestSlice<T extends SliceRow>(
  list: T[],
  held: ReadonlyMap<string, ReadonlySet<number>>,
  key: string,
  rows: T[]
): { list: T[]; held: Map<string, Set<number>> } {
  const nextHeld = new Map<string, Set<number>>()
  for (const [k, ids] of held) nextHeld.set(k, new Set(ids))
  const prev = nextHeld.get(key) ?? new Set<number>()
  const next = new Set(rows.map((row) => row.id))
  nextHeld.set(key, next)
  const keep = new Set<number>()
  for (const ids of nextHeld.values()) for (const id of ids) keep.add(id)
  const byId = new Map(list.map((row) => [row.id, row]))
  for (const id of prev) if (!keep.has(id)) byId.delete(id)
  for (const row of rows) byId.set(row.id, row)
  return { list: [...byId.values()], held: nextHeld }
}
