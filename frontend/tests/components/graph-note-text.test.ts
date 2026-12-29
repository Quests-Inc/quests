import { expect, mock, test } from 'bun:test'

import { flushSync, mount, unmount } from 'svelte'

mock.module('@/shared/api/http.ts', () => ({
  BASE: '',
  onUnauthorized: null,
  setUnauthorizedHandler() {},
  UnauthorizedError: class extends Error {},
  quietQs: () => '',
  request: async () => ({ effective: [] }),
}))

let requests = 0
let requestedIds: number[] = []
let fail = false
const endingFor = (id: number) => `Конец полной заметки #${id}`
mock.module('@/shared/api/notes.ts', () => ({
  getNote: async (id: number) => {
    requests++
    requestedIds.push(id)
    if (fail) throw new Error('offline')
    return { description: `${'Текст '.repeat(900)}\n\n${endingFor(id)}` }
  },
}))
const { default: Card } = await import('@/widgets/graph-canvas/ui/GraphCard.svelte')

async function show(extra: Record<string, unknown> = {}) {
  const target = document.createElement('div')
  document.body.append(target)
  const app = mount(Card, {
    target,
    props: {
      n: {
        key: 'note:12',
        id: 12,
        type: 'note',
        title: 'Note',
        desc: 'a'.repeat(4000) + '…',
        x: 0,
        y: 0,
        w: 280,
        h: 300,
        links: 0,
        depth: 0,
      },
      ready: true,
      onCardDown() {},
      onCtx() {},
      onStartEdit() {},
      onFinishEdit() {},
      onOpenMore() {},
      onShowChanges() {},
      ...extra,
    },
  })
  flushSync()
  await new Promise((resolve) => setTimeout(resolve, 0))
  flushSync()
  return {
    target,
    async close() {
      await unmount(app)
      target.remove()
    },
  }
}

test('a readable note loads and displays text beyond the graph preview', async () => {
  requests = 0
  requestedIds = []
  const view = await show()
  expect(requests).toBe(1)
  expect(requestedIds).toEqual([12])
  expect(view.target.textContent).toContain(endingFor(12))
  await view.close()
})

test('overview cards and draft edits do not load note bodies', async () => {
  requests = 0
  for (const extra of [{ tier: 'lite' }, { tier: 'title' }, { ready: false }, { changed: true }]) {
    const view = await show(extra)
    await view.close()
  }
  expect(requests).toBe(0)
})

test('failed full text loading can be retried', async () => {
  requestedIds = []
  fail = true
  const view = await show()
  fail = false
  const retry = [...view.target.querySelectorAll('button')].find((button) => button.textContent?.includes('Повторить'))!
  expect(retry).toBeDefined()
  retry.click()
  flushSync()
  await new Promise((resolve) => setTimeout(resolve, 0))
  flushSync()
  expect(requestedIds).toEqual([12, 12])
  expect(view.target.textContent).toContain(endingFor(12))
  await view.close()
})

test('measuring deferred cards show placeholders without requesting bodies', async () => {
  requests = 0
  const view = await show({ ready: false, deferContent: true })
  expect(view.target.querySelector('.note-outline')).not.toBeNull()
  expect(view.target.querySelector('.md')).toBeNull()
  expect(requests).toBe(0)
  await view.close()
})

test('a private note stays shut until Show, and does not draw a text silhouette', async () => {
  requests = 0
  requestedIds = []
  const view = await show({
    n: {
      key: 'note:7',
      id: 7,
      type: 'note',
      title: 'Тайная',
      desc: '',
      private: true,
      x: 0,
      y: 0,
      w: 280,
      h: 300,
      links: 0,
      depth: 0,
    },
    tier: 'full',
  })
  expect(view.target.textContent).toContain('Показать')
  expect(view.target.textContent).toContain('Тайная')
  expect(view.target.querySelector('.note-outline')).toBeNull()
  expect(view.target.querySelector('.md')).toBeNull()
  expect(requests).toBe(0)
  const showBtn = [...view.target.querySelectorAll('button')].find((button) =>
    button.textContent?.includes('Показать')
  )!
  showBtn.click()
  flushSync()
  await new Promise((resolve) => setTimeout(resolve, 0))
  flushSync()
  expect(requests).toBe(1)
  expect(requestedIds).toEqual([7])
  expect(view.target.textContent).toContain(endingFor(7))
  expect(view.target.textContent).not.toContain('Показать')
  await view.close()
})

test('visible deferred cards mount content after placeholders have painted', async () => {
  requests = 0
  requestedIds = []
  const view = await show({ deferContent: true })
  for (let i = 0; i < 12; i++) {
    await new Promise((resolve) => setTimeout(resolve, 20))
    flushSync()
    if (requests > 0) break
  }
  expect(requests).toBe(1)
  expect(requestedIds).toEqual([12])
  expect(view.target.textContent).toContain(endingFor(12))
  await view.close()
})
