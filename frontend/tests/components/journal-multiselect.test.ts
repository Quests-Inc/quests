import { expect, test } from 'bun:test'

import { createMultiSelect, pickRange } from '@/shared/lib/multiSelect.svelte.ts'

import { inRoot } from './root.svelte.ts'

const order = [5, 6, 7, 8, 9]

function make() {
  let ms!: ReturnType<typeof createMultiSelect>
  inRoot(() => {
    ms = createMultiSelect()
  })
  return { ms }
}

test('обычное открытие и снятая точка не задают начало диапазона', () => {
  const { ms } = make()
  ms.click({}, 5, order)
  ms.click({ shiftKey: true }, 7, order)
  expect(ms.list).toEqual([7])
  ms.click({ ctrlKey: true }, 7, order)
  ms.click({ shiftKey: true }, 6, order)
  expect(ms.list).toEqual([6])
  ms.click({ shiftKey: true }, 8, order)
  expect(ms.list).toEqual([6, 7, 8])
})

test('исчезнувшая точка диапазона и Ctrl+A не оставляют старый якорь', () => {
  const { ms } = make()
  ms.click({ ctrlKey: true }, 5, order)
  ms.prune((id) => id !== 5)
  ms.click({ shiftKey: true }, 7, order)
  expect(ms.list).toEqual([7])
  ms.selectAll(order)
  ms.click({ shiftKey: true }, 9, order)
  expect(ms.list).toEqual([9])
})

test('pickRange: диапазон в любую сторону, нет в списке — только цель', () => {
  expect(pickRange(order, 6, 8)).toEqual([6, 7, 8])
  expect(pickRange(order, 8, 6)).toEqual([6, 7, 8])
  expect(pickRange(order, 99, 7)).toEqual([7])
})

test('Ctrl-клик добавляет и убирает; открытый квест не входит в выделение', () => {
  const { ms } = make()
  expect(ms.click({ ctrlKey: true }, 7, order)).toBe(true)
  expect(ms.list.sort()).toEqual([7])
  ms.click({ metaKey: true }, 7, order)
  expect(ms.list).toEqual([])
  expect(ms.size).toBe(0)
})

test('Shift-клик: диапазон от якоря, повторный Shift пересчитывает от того же якоря', () => {
  const { ms } = make()
  expect(ms.click({ ctrlKey: true }, 6, order)).toBe(true) // первая явная точка
  ms.click({ shiftKey: true }, 8, order)
  expect(ms.list.sort()).toEqual([6, 7, 8])
  ms.click({ shiftKey: true }, 5, order)
  expect(ms.list.sort()).toEqual([5, 6])
})

test('Ctrl+Shift добавляет диапазон к выбранному', () => {
  const { ms } = make()
  ms.click({ ctrlKey: true }, 5, order)
  ms.click({ ctrlKey: true, shiftKey: true }, 7, order)
  expect(ms.list.sort()).toEqual([5, 6, 7])
  ms.click({ ctrlKey: true }, 9, order)
  ms.click({ ctrlKey: true, shiftKey: true }, 9, order)
  expect(ms.has(9)).toBe(true)
})

test('обычный клик сбрасывает выделение и отдаёт строку вызывающему', () => {
  const { ms } = make()
  ms.click({ ctrlKey: true }, 6, order)
  ms.click({ ctrlKey: true }, 7, order)
  expect(ms.click({}, 9, order)).toBe(false)
  expect(ms.size).toBe(0)
})

test('targets: группа, если квест в ней, иначе он один; prune убирает исчезнувшие', () => {
  const { ms } = make()
  ms.click({ ctrlKey: true }, 6, order)
  ms.click({ ctrlKey: true }, 7, order)
  expect(ms.targets(7).sort()).toEqual([6, 7])
  expect(ms.targets(9)).toEqual([9])
  ms.prune((id) => id !== 6)
  expect(ms.list).toEqual([7])
  expect(ms.targets(7)).toEqual([7])
})
