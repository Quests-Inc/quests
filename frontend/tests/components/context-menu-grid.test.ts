import { expect, test } from 'bun:test'

import { flushSync, mount, unmount } from 'svelte'

import ContextMenu from '@/shared/ui/ContextMenu.svelte'

const items = [
  {
    id: 'table',
    label: 'Таблица',
    children: [{ id: 'table-none', label: 'Без шапки', grid: 10 }],
  },
]

test('подменю сетки сжимается по ячейкам, а не по общей ширине меню', () => {
  const target = document.createElement('div')
  document.body.append(target)
  const app = mount(ContextMenu, {
    target,
    props: { open: true, x: 40, y: 40, items, onSelect: () => {}, onClose: () => {} },
  })
  flushSync()
  const table = [...target.querySelectorAll('button')].find((b) => b.textContent?.includes('Таблица'))
  table?.dispatchEvent(new MouseEvent('mouseenter', { bubbles: true }))
  flushSync()
  const none = [...document.body.querySelectorAll('button')].find((b) => b.textContent?.includes('Без шапки'))
  none?.dispatchEvent(new MouseEvent('mouseenter', { bubbles: true }))
  flushSync()
  const panel = document.body.querySelector('.ctx-menu--grid') as HTMLElement
  const grid = panel.querySelector('.ctx-grid') as HTMLElement
  expect(panel).not.toBeNull()
  const style = getComputedStyle(panel)
  expect(style.width).toBe('max-content')
  expect(style.minWidth === '0px' || style.minWidth === '0').toBe(true)
  expect(grid.querySelectorAll('button').length).toBe(25)
  unmount(app)
  target.remove()
})
