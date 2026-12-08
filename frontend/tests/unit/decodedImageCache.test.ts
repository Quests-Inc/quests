import { afterEach, beforeEach, expect, test } from 'bun:test'

import { resetDecodedImageCache, retainDecodedImage } from '@/shared/lib/decodedImageCache.ts'

const originalFetch = globalThis.fetch
const originalCreateImageBitmap = globalThis.createImageBitmap
let requests = 0
let decodes = 0
let closed = 0

beforeEach(() => {
  requests = 0
  decodes = 0
  closed = 0
  globalThis.fetch = async () => {
    requests++
    return { ok: true, blob: async () => new Blob(['image']) } as Response
  }
  globalThis.createImageBitmap = async () => {
    decodes++
    return { width: 256, height: 128, close: () => closed++ } as ImageBitmap
  }
})

afterEach(() => {
  resetDecodedImageCache()
  globalThis.fetch = originalFetch
  globalThis.createImageBitmap = originalCreateImageBitmap
})

test('decoded images are shared, retained after unmount and decoded only once', async () => {
  const first = retainDecodedImage('/image?revision=1&thumb=256')
  const second = retainDecodedImage('/image?revision=1&thumb=256')
  const [a, b] = await Promise.all([first.promise, second.promise])
  expect(a).toBe(b)
  expect(requests).toBe(1)
  expect(decodes).toBe(1)
  first.release()
  second.release()

  const again = retainDecodedImage('/image?revision=1&thumb=256')
  expect(await again.promise).toBe(a)
  expect(requests).toBe(1)
  expect(decodes).toBe(1)
  again.release()
  expect(closed).toBe(0)
})

test('different attachment revisions do not share stale decoded pixels', async () => {
  const old = retainDecodedImage('/image?revision=1&thumb=256')
  await old.promise
  old.release()
  const current = retainDecodedImage('/image?revision=2&thumb=256')
  await current.promise
  current.release()
  expect(requests).toBe(2)
  expect(decodes).toBe(2)
})
