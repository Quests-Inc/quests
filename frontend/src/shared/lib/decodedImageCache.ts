import { getAttachmentImageBlob } from '@/shared/api/image.ts'

import { enqueueMedia, resetMediaQueue } from './mediaQueue.ts'

export type DecodedImage = {
  bitmap: ImageBitmap
  width: number
  height: number
}

type Entry = {
  url: string
  uses: number
  started: boolean
  settled: boolean
  touched: number
  bytes: number
  image: DecodedImage | null
  promise: Promise<DecodedImage>
  resolve: (image: DecodedImage) => void
  reject: (reason: Error) => void
  cancelQueue: () => void
}

export type ImageLease = {
  promise: Promise<DecodedImage>
  release: () => void
}

const MAX_BYTES = 192 << 20
const MAX_IMAGES = 128
const cache = new Map<string, Entry>()
let clock = 0
let bytes = 0

function discard(entry: Entry) {
  if (cache.get(entry.url) !== entry) return
  cache.delete(entry.url)
  if (entry.image) {
    bytes -= entry.bytes
    entry.image.bitmap.close()
    entry.image = null
  }
}

function trim() {
  if (bytes <= MAX_BYTES && cache.size <= MAX_IMAGES) return
  const candidates = [...cache.values()]
    .filter((entry) => entry.settled && entry.uses === 0 && entry.image)
    .sort((a, b) => a.touched - b.touched)
  for (const entry of candidates) {
    discard(entry)
    if (bytes <= MAX_BYTES && cache.size <= MAX_IMAGES) break
  }
}

async function decode(url: string): Promise<DecodedImage> {
  const bitmap = await createImageBitmap(await getAttachmentImageBlob(url))
  return { bitmap, width: bitmap.width, height: bitmap.height }
}

function start(entry: Entry) {
  entry.cancelQueue = enqueueMedia((release) => {
    entry.started = true
    void decode(entry.url)
      .then((image) => {
        if (cache.get(entry.url) !== entry) {
          image.bitmap.close()
          return
        }
        entry.image = image
        entry.bytes = image.width * image.height * 4
        entry.settled = true
        entry.touched = ++clock
        bytes += entry.bytes
        entry.resolve(image)
        trim()
      })
      .catch((error: unknown) => {
        discard(entry)
        entry.reject(error instanceof Error ? error : new Error(String(error)))
      })
      .finally(release)
  })
}

function createEntry(url: string): Entry {
  let resolvePromise!: (image: DecodedImage) => void
  let rejectPromise!: (reason: Error) => void
  const promise = new Promise<DecodedImage>((resolve, reject) => {
    resolvePromise = resolve
    rejectPromise = reject
  })
  const entry: Entry = {
    url,
    uses: 0,
    started: false,
    settled: false,
    touched: ++clock,
    bytes: 0,
    image: null,
    promise,
    resolve: resolvePromise,
    reject: rejectPromise,
    cancelQueue: () => {},
  }
  promise.catch(() => {})
  cache.set(url, entry)
  start(entry)
  return entry
}

export function retainDecodedImage(url: string): ImageLease {
  const entry = cache.get(url) ?? createEntry(url)
  entry.uses++
  entry.touched = ++clock
  let released = false
  return {
    promise: entry.promise,
    release: () => {
      if (released) return
      released = true
      entry.uses--
      if (!entry.started && entry.uses === 0) {
        entry.cancelQueue()
        discard(entry)
        entry.reject(new Error('image load cancelled'))
      } else {
        trim()
      }
    },
  }
}

export function resetDecodedImageCache() {
  for (const entry of cache.values()) {
    entry.cancelQueue()
    discard(entry)
    if (!entry.settled) entry.reject(new Error('image cache reset'))
  }
  cache.clear()
  bytes = 0
  clock = 0
  resetMediaQueue()
}
