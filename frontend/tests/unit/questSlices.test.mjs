import { expect, test } from 'bun:test'

import { applyQuestSlice } from '../../src/entities/quest/model/questSlices.ts'

test('срез заменяет свои id и не трогает чужие', () => {
  const first = applyQuestSlice([{ id: 1 }, { id: 2 }], new Map(), 'open', [{ id: 1 }, { id: 2 }])
  const withClosed = applyQuestSlice(first.list, first.held, 'ids:9', [{ id: 9 }])
  const dropped = applyQuestSlice(withClosed.list, withClosed.held, 'open', [{ id: 2 }])
  expect(dropped.list.map((row) => row.id).sort()).toEqual([2, 9])
  const gone = applyQuestSlice(dropped.list, dropped.held, 'ids:9', [])
  gone.held.delete('ids:9')
  expect(gone.list.map((row) => row.id)).toEqual([2])
})
