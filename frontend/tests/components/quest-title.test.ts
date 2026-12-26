import { afterEach, expect, test } from 'bun:test'

import { flushSync, mount, tick, unmount } from 'svelte'

import QuestTitle from '@/widgets/quest-detail/ui/QuestTitle.svelte'

import { installFakeApi } from './fakeApi.ts'

let cleanup = () => {}
afterEach(() => cleanup())
async function show() {
  const fake = installFakeApi()
  const target = document.createElement('div')
  document.body.append(target)
  const quest = fake.data.quests[0]
  const app = mount(QuestTitle, { target, props: { quest, title: quest.title } })
  cleanup = () => {
    unmount(app)
    target.remove()
    fake.restore()
  }
  flushSync()
  target.querySelector('h2')!.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }))
  await tick()
  const input = target.querySelector('textarea')!
  const change = (value: string) => {
    input.value = value
    input.dispatchEvent(new Event('input', { bubbles: true }))
  }
  return { target, input, change, fake }
}
test('double click focuses the title; Enter saves only the title', async () => {
  const { target, input, change, fake } = await show()
  expect(document.activeElement).toBe(input)
  change('Новое название')
  input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
  await new Promise((resolve) => setTimeout(resolve, 10))
  expect(fake.data.quests[0].title).toBe('Новое название')
  expect(fake.data.quests[0].description).toBe('Описание note=1')
  expect(target.querySelector('textarea')).toBeNull()
})
test('Escape cancels without saving', async () => {
  const { target, input, change, fake } = await show()
  change('Отменено')
  input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
  await tick()
  expect(fake.data.quests[0].title).toBe('Первый квест')
  expect(target.querySelector('textarea')).toBeNull()
})
test('blur saves, while a blank title remains editable', async () => {
  const { target, input, change, fake } = await show()
  change('   ')
  input.dispatchEvent(new Event('blur'))
  await tick()
  expect(target.querySelector('[role="alert"]')?.textContent).toBe('Введите название')
  expect(fake.data.quests[0].title).toBe('Первый квест')
  change('По клику вне поля')
  input.dispatchEvent(new Event('blur'))
  await new Promise((resolve) => setTimeout(resolve, 10))
  expect(fake.data.quests[0].title).toBe('По клику вне поля')
})
