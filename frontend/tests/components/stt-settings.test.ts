import { expect, test } from 'bun:test'

import { sttSettings } from '@/shared/model/sttSettings.svelte.ts'

test('адрес распознавания читается с сервера, язык входит в сохранение', async () => {
  const previous = globalThis.fetch
  let saved: { language?: string; api_key?: string } | null = null
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.endsWith('/api/stt') && (init?.method ?? 'GET') === 'GET') {
      return new Response(
        JSON.stringify({
          base_url: 'http://192.168.1.152:8000',
          model: 'whisper-1',
          has_key: false,
          enabled: true,
          language: 'ru',
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      )
    }
    if (url.endsWith('/api/stt') && init?.method === 'PUT') {
      saved = JSON.parse(String(init.body))
      return new Response(
        JSON.stringify({
          base_url: saved && 'base_url' in saved ? String((saved as { base_url: string }).base_url) : '',
          model: 'whisper-1',
          has_key: false,
          enabled: true,
          language: saved?.language ?? 'auto',
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      )
    }
    return new Response('no', { status: 404 })
  }) as typeof fetch
  try {
    // pull() must finish first: the debounced save only arms once the server state is loaded.
    await new Promise((resolve) => setTimeout(resolve, 50))
    sttSettings.baseUrl = 'http://192.168.1.152:8000'
    sttSettings.language = 'en'
    await new Promise((resolve) => setTimeout(resolve, 450))
    expect(sttSettings.enabled).toBe(true)
    expect(sttSettings.model).toBe('whisper-1')
    expect(saved?.language).toBe('en')
    sttSettings.language = 'auto'
    await new Promise((resolve) => setTimeout(resolve, 450))
    expect(saved?.language).toBe('')
  } finally {
    globalThis.fetch = previous
  }
})
