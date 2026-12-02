import { expect, test } from 'bun:test'

import { localModels } from '@/shared/model/localModels.svelte.ts'

test('полка моделей читает имена, а не пути', async () => {
  const previous = globalThis.fetch
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    if (String(input).endsWith('/api/models')) {
      return new Response(
        JSON.stringify({
          installed: { punct: ['rupunct-big'], lines: ['rubert-tiny2'], emphasis: ['rubert-base'] },
          selected: { punct: 'rupunct-big', lines: '', emphasis: '' },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } }
      )
    }
    return new Response('no', { status: 404 })
  }) as typeof fetch
  try {
    await localModels.load()
    expect(localModels.installed.lines).toEqual(['rubert-tiny2'])
    expect(localModels.punct).toBe('rupunct-big')
    expect(localModels.emphasis).toBe('')
    expect(localModels.error).toBe('')
  } finally {
    globalThis.fetch = previous
  }
})
