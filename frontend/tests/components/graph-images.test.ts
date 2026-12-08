import { afterEach, beforeEach, expect, test } from 'bun:test'

import { flushSync, mount, unmount } from 'svelte'

import { resetDecodedImageCache } from '@/shared/lib/decodedImageCache.ts'

import Harness from './GraphImageHarness.svelte'

const originalFetch = globalThis.fetch
const originalCreateImageBitmap = globalThis.createImageBitmap
let requests: string[]

beforeEach(() => {
  requests = []
  globalThis.fetch = async (input) => {
    requests.push(String(input))
    return { ok: true, blob: async () => new Blob(['image']) } as Response
  }
  globalThis.createImageBitmap = async () => ({ width: 128, height: 96, close() {} }) as ImageBitmap
})

afterEach(() => {
  resetDecodedImageCache()
  globalThis.fetch = originalFetch
  globalThis.createImageBitmap = originalCreateImageBitmap
})

async function nextFrame() {
  await new Promise((resolve) => requestAnimationFrame(() => resolve(undefined)))
  flushSync()
}

test('preview starts small, increases on demand and does not reload a lower quality while zooming out', async () => {
  const target = document.createElement('div')
  document.body.append(target)
  const app = mount(Harness, { target })
  flushSync()
  await nextFrame()
  const src = () => requests.at(-1)
  expect(src()).toContain('thumb=128')
  const input = target.querySelector('input')!
  const resize = async (value: number) => {
    input.value = String(value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
    flushSync()
    await new Promise((r) => setTimeout(r, 300))
    flushSync()
    await nextFrame()
  }
  await resize(600)
  expect(src()).toContain('thumb=1024')
  await resize(70)
  expect(src()).toContain('thumb=1024')
  await resize(3000)
  expect(src()).not.toContain('thumb=')
  await unmount(app)
  target.remove()
})

test('a raster card has a real initial height before the first image is decoded', async () => {
  const { default: Card } = await import('@/widgets/graph-canvas/ui/GraphCard.svelte')
  const target = document.createElement('div')
  document.body.append(target)
  const app = mount(Card, {
    target,
    props: {
      n: {
        key: 'attachment:42',
        id: 42,
        type: 'attachment',
        title: 'Image.png',
        mime: 'image/png',
        x: 0,
        y: 0,
        w: 0,
        h: 0,
        links: 0,
        depth: 0,
      },
      raster: true,
      ready: false,
      onCardDown: () => {},
      onCtx: () => {},
      onStartEdit: () => {},
      onFinishEdit: () => {},
      onOpenMore: () => {},
      onShowChanges: () => {},
    },
  })
  flushSync()
  await nextFrame()
  const card = target.querySelector<HTMLElement>('.gcard')!
  expect(parseFloat(card.style.height)).toBeGreaterThan(50)
  expect(card.querySelector('canvas')).not.toBeNull()
  await unmount(app)
  target.remove()
})
