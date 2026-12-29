import { expect, test } from 'bun:test'

import { sttSettings } from '@/shared/model/sttSettings.svelte.ts'

test('статус распознавания читается с сервера (host-managed, read-only)', async () => {
  const previous = globalThis.fetch
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.endsWith('/api/stt') && (init?.method ?? 'GET') === 'GET') {
      return new Response(
        JSON.stringify({
          model: 'whisper-1',
          has_key: true,
          enabled: true,
          language: 'ru',
          managed_by: 'host',
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      )
    }
    return new Response('no', { status: 404 })
  }) as typeof fetch
  try {
    await sttSettings.refresh()
    expect(sttSettings.enabled).toBe(true)
    expect(sttSettings.model).toBe('whisper-1')
    expect(sttSettings.language).toBe('ru')
    expect(sttSettings.hasKey).toBe(true)
  } finally {
    globalThis.fetch = previous
  }
})
