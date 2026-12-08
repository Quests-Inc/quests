import { expect, test } from 'bun:test'

import { noteListEscape } from '@/pages/notes/model/noteEscape.ts'

const open = { taken: false, typing: false, overlay: false, multi: 0, open: true }

test('Esc закрывает открытую заметку', () => {
  expect(noteListEscape(open)).toBe('close')
})

test('сначала снимается выделение, заметка остаётся', () => {
  expect(noteListEscape({ ...open, multi: 2 })).toBe('clear-multi')
  expect(noteListEscape({ ...open, multi: 0 })).toBe('close')
})

test('режим «Текст», поле, оверлей и чужой обработчик Esc не закрывают заметку', () => {
  expect(noteListEscape({ ...open, taken: true })).toBe('ignore')
  expect(noteListEscape({ ...open, typing: true })).toBe('ignore')
  expect(noteListEscape({ ...open, overlay: true })).toBe('ignore')
})

test('без открытой заметки и без выделения Esc ничего не делает', () => {
  expect(noteListEscape({ ...open, open: false })).toBe('ignore')
})
