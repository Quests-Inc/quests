import { expect, test } from 'bun:test'

import { createVoiceRecorder, recClock } from '@/pages/notes/model/voiceRecorder.svelte.ts'

/** A MediaRecorder stand-in: start/pause/resume/stop with the async onstop contract. */
class FakeRecorder {
  static last: FakeRecorder | null = null
  state = 'inactive'
  mimeType = 'audio/webm'
  ondataavailable: ((event: { data: Blob }) => void) | null = null
  onstop: (() => void) | null = null
  paused = false

  constructor() {
    FakeRecorder.last = this
  }

  start() {
    this.state = 'recording'
  }

  pause() {
    this.paused = true
    this.state = 'paused'
  }

  resume() {
    this.paused = false
    this.state = 'recording'
  }

  stop() {
    this.state = 'inactive'
    this.ondataavailable?.({ data: new Blob([new Uint8Array(100)], { type: 'audio/webm' }) })
    this.onstop?.()
  }
}

const fakeStream = { getTracks: () => [{ stop() {} }] }

function recorderHarness() {
  const inserted: string[] = []
  let changed = 0
  const rec = createVoiceRecorder({
    selectedId: () => 7,
    blocked: () => false,
    insert: (text) => inserted.push(text),
    onChanged: () => changed++,
  })
  return { rec, inserted, changed: () => changed }
}

test('recClock formats mm:ss', () => {
  expect(recClock(0)).toBe('0:00')
  expect(recClock(65)).toBe('1:05')
})

test('запись: пауза держит тейк, Готово открывает переслушивание, сохранение вставляет блок', async () => {
  const previousRecorder = (globalThis as { MediaRecorder?: unknown }).MediaRecorder
  const previousFetch = globalThis.fetch
  ;(globalThis as { MediaRecorder?: unknown }).MediaRecorder = FakeRecorder
  let uploads = 0
  globalThis.fetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    if (String(_input).includes('/attachments') && init?.method === 'POST') {
      uploads++
      return new Response(JSON.stringify({ id: 42, filename: 'voice-1.webm' }), {
        status: 201,
        headers: { 'Content-Type': 'application/json' },
      })
    }
    return new Response('no', { status: 404 })
  }) as typeof fetch

  const previousGUM = navigator.mediaDevices?.getUserMedia
  Object.assign(navigator, {
    mediaDevices: { getUserMedia: async () => fakeStream },
  })

  try {
    const { rec, inserted, changed } = recorderHarness()
    await rec.start()
    expect(rec.recording).toBe(true)
    expect(rec.reviewRec).toBe(null)

    rec.pause()
    expect(rec.recPaused).toBe(true)
    rec.resume()
    expect(rec.recPaused).toBe(false)

    rec.finish()
    expect(rec.recording).toBe(false)
    const review = rec.reviewRec
    expect(review && review.blob.size).toBe(100)

    // Cancelled takes never open the review modal.
    await rec.start()
    rec.cancel()
    expect(rec.recording).toBe(false)
    expect(rec.reviewRec).toBe(review) // the modal from the finished take is untouched

    await rec.keep()
    expect(uploads).toBe(1)
    expect(inserted).toHaveLength(1)
    expect(inserted[0]).toContain('](attachment=42)')
    expect(inserted[0]).not.toContain('"audio"')
    expect(changed()).toBe(1)
    expect(rec.reviewRec).toBe(null)
  } finally {
    ;(globalThis as { MediaRecorder?: unknown }).MediaRecorder = previousRecorder
    globalThis.fetch = previousFetch
    if (previousGUM) Object.assign(navigator, { mediaDevices: { getUserMedia: previousGUM } })
  }
})
