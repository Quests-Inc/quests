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
  expect(selected.slice(0, 2)).toEqual(['sum', 'facts'])
})
