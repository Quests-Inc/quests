import { afterAll, beforeAll, expect, test } from 'bun:test'

import { flushSync, mount, unmount } from 'svelte'

import { fixtureData, installFakeApi, type Fake } from './fakeApi.ts'

const data = fixtureData()
data.quests.push({
  ...data.quests[0],
  id: 508,
  title: 'Собрать ингредиенты для пирогов',
  description: 'Список к quest=1',
  status: 'completed',
  completed_at: '2026-11-03T16:39:44Z',
  questline_id: null,
  questline_title: '',
  steps_total: 1,
  progress_label: '1/1',
  steps: [
    {
      id: 1781,
      quest_id: 508,
      title: 'Тыква — 600 г',
      description: '',
      progress_current: 1,
      progress_total: 1,
      sort_order: 0,
      wait_previous: false,
      run_mode: 'poll',
    },
  ],
} as never)
data.quests.push({
  ...data.quests[0],
  id: 509,
  title: 'Раздать пироги соседям',
  description: '',
  status: 'completed',
  completed_at: '2026-11-04T12:00:00Z',
  questline_id: null,
  questline_title: '',
  steps_total: 0,
  progress_label: '0/0',
  steps: [],
} as never)
data.quests[0].description = 'Описание note=1. Связано: quest=509.'
data.notes.push({
  ...data.notes[0],
  id: 342,
  title: 'Американский тыквенный пирог',
  description: 'Актуальный список покупок: quest=508.',
  parent_id: null,
} as never)

let fake: Fake
let App: any
let app: any
let target: HTMLElement
const errors: string[] = []
const realError = console.error

beforeAll(async () => {
  fake = installFakeApi(data)
  console.error = (...a: unknown[]) => void errors.push(a.map(String).join(' '))
  window.matchMedia = ((q: string) => ({
    matches: false,
    media: q,
    addEventListener() {},
    removeEventListener() {},
  })) as any
  window.scrollTo = (() => {}) as any
  ;(globalThis as any).ResizeObserver = class {
    observe() {}
    disconnect() {}
    unobserve() {}
  }
  App = (await import('@/app/App.svelte')).default
})

afterAll(() => {
  app && unmount(app)
  fake.restore()
  console.error = realError
})

const settle = async (ms = 80) => {
  await new Promise((r) => setTimeout(r, ms))
  flushSync()
}

async function openAt(search: string) {
  if (app) unmount(app)
  target?.remove()
  document.body.innerHTML = ''
  history.replaceState(null, '', `/${search}`)
  target = document.createElement('div')
  document.body.append(target)
  app = mount(App, { target })
  await settle(200)
}

test('в заметке ссылка quest=N подписана названием завершённого квеста, клик открывает сам квест', async () => {
  await openAt('?note=342')
  expect(fake.log.some((l) => l.startsWith('GET /api/quests?ids=508'))).toBe(true)
  const link = document.querySelector('.notes__preview a[href="?quest=508"], .md a[href="?quest=508"]') as HTMLElement
  expect(link).toBeTruthy()
  expect(link.textContent).toContain('Собрать ингредиенты для пирогов')

  fake.log.length = 0
  link.click()
  await settle(200)
  expect(window.questsNav!.currentTab()).toBe('journal')
  expect(location.search).toBe('?quest=508')
  expect(document.querySelector('.detail__title')?.textContent).toContain('Собрать ингредиенты для пирогов')
  expect(document.body.textContent).toContain('Тыква — 600 г')
  expect(document.querySelector('.quest-row[data-qid="508"].quest-row--active')).not.toBeNull()
  expect(fake.log.filter((l) => l.startsWith('GET /api/quests?ids=508')).length).toBeLessThanOrEqual(1)
})

test('прямой заход по ?quest=508 рисует завершённый квест и его строку в сайдбаре', async () => {
  await openAt('?quest=508')
  expect(document.querySelector('.detail__title')?.textContent).toContain('Собрать ингредиенты для пирогов')
  expect(document.querySelector('.quest-row[data-qid="508"].quest-row--active')).not.toBeNull()
})

test('в описании открытого квеста ссылка на закрытый квест догружается и подписывается названием', async () => {
  await openAt('?quest=1')
  expect(fake.log.some((l) => l.startsWith('GET /api/quests?ids=509'))).toBe(true)
  const link = document.querySelector('.md a[href="?quest=509"]') as HTMLElement
  expect(link).toBeTruthy()
  expect(link.textContent).toContain('Раздать пироги соседям')
})

test('за сценарий не было ошибок в консоль', () => {
  expect(errors.filter((e) => !/not implemented|deprecated/i.test(e))).toEqual([])
})
