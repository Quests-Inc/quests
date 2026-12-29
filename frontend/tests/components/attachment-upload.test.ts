import { afterEach, expect, test } from 'bun:test'

import { uploadAttachment } from '@/shared/api/attachments.ts'

type Step = { progress?: number; sentAll?: boolean; status?: number; body?: string; networkError?: boolean }

class FakeXHR {
  static steps: Step[] = []
  static urls: string[] = []
  upload: {
    onprogress: ((e: { lengthComputable: boolean; loaded: number; total: number }) => void) | null
    onload: (() => void) | null
  } = {
    onprogress: null,
    onload: null,
  }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  ontimeout: (() => void) | null = null
  status = 0
  responseText = ''
  withCredentials = false
  responseType = ''
  timeout = 0
  private step!: Step

  constructor() {
    FakeXHR.steps.push({})
  }
  open(_method: string, url: string) {
    FakeXHR.urls.push(url)
  }
  getResponseHeader(name: string) {
    return name === 'Content-Type' ? 'application/json' : null
  }
  send() {
    const step = FakeXHR.steps.shift()!
    this.step = step
    queueMicrotask(() => {
      if (step.progress != null) this.upload.onprogress?.({ lengthComputable: true, loaded: step.progress, total: 100 })
      if (step.sentAll) this.upload.onload?.()
      if (step.networkError) {
        this.onerror?.()
        return
      }
      this.status = step.status ?? 201
      this.responseText = step.body ?? '{"id":5,"filename":"a.txt"}'
      this.onload?.()
    })
  }
}

const realXHR = globalThis.XMLHttpRequest
const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.XMLHttpRequest = realXHR
  globalThis.fetch = realFetch
  FakeXHR.steps = []
  FakeXHR.urls = []
})

function useXHR(steps: Step[]) {
  FakeXHR.steps = [...steps]
  globalThis.XMLHttpRequest = FakeXHR as unknown as typeof XMLHttpRequest
}

test('обрыв на середине: повторяет попытку и сообщает прогресс', async () => {
  useXHR([
    { progress: 40, networkError: true },
    { progress: 100, sentAll: true, body: '{"id":9,"filename":"a.txt"}' },
  ])
  const seen: (number | null)[] = []
  const saved = await uploadAttachment('quest', 1, new File(['hello'], 'a.txt'), '', {
    onProgress: (p) => seen.push(p),
  })
  expect(saved.id).toBe(9)
  expect(FakeXHR.urls).toEqual(['/api/quests/1/attachments', '/api/quests/1/attachments'])
  expect(seen).toEqual([40, 100, null])
})

test('обрыв после полной отправки: не плодит дубль, если сервер уже сохранил файл', async () => {
  useXHR([{ sentAll: true, networkError: true }])
  let posts = 0
  let listCalls = 0
  globalThis.fetch = (async (input: any) => {
    const url = String(input)
    if (url.includes('/api/quests/1/attachments')) {
      listCalls++
      const body =
        listCalls === 1
          ? []
          : [{ id: 12, filename: 'a.txt', size_bytes: 5, uploaded_at: new Date().toISOString() }]
      return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }
    posts++
    return new Response('{}', { status: 500 })
  }) as typeof fetch

  const saved = await uploadAttachment('quest', 1, new File(['hello'], 'a.txt'))
  expect(saved.id).toBe(12)
  expect(FakeXHR.urls).toHaveLength(1)
  expect(posts).toBe(0)
})

test('413 от прокси не повторяется, а внятный detail доходит до пользователя', async () => {
  useXHR([{ status: 413, body: '{"detail":"file exceeds the 25 MB upload limit"}' }])
  await expect(uploadAttachment('quest', 1, new File(['hello'], 'a.txt'))).rejects.toThrow(
    'file exceeds the 25 MB upload limit'
  )
  expect(FakeXHR.urls).toHaveLength(1)
})

test('устойчивый обрыв сети: после трёх попыток честная ошибка', async () => {
  useXHR([{ networkError: true }, { networkError: true }, { networkError: true }])
  await expect(uploadAttachment('quest', 1, new File(['hello'], 'a.txt'))).rejects.toThrow('соединение оборвалось')
  expect(FakeXHR.urls).toHaveLength(3)
})
