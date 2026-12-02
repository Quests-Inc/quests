import { expect, test } from 'bun:test'

import { noteInsertItems } from '@/pages/notes/model/noteInsertMenu.ts'

const base = {
  selection: false,
  recording: false,
  busy: false,
  ready: true,
  files: [],
  linkKinds: [['note', 'Заметка']] as const,
}

test('выделение добавляет суммаризацию и факты', () => {
  const plain = noteInsertItems(base).map((item) => item.id)
  expect(plain).not.toContain('sum')
  const selected = noteInsertItems({ ...base, selection: true }).map((item) => item.id)
  expect(selected.slice(0, 3)).toEqual(['sum', 'facts', 'mark'])
  const mark = noteInsertItems({ ...base, selection: true }).find((item) => item.id === 'mark')
  expect(mark?.children?.map((item) => item.id)).toEqual(['marks', 'keys', 'code', 'mark-sep', 'all'])
})
