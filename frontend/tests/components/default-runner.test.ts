import { expect, mock, test } from 'bun:test'

import { flushSync, mount, unmount } from 'svelte'
const real = await import('@/shared/api/client.ts')
const writes: unknown[][] = []
mock.module('@/shared/api/client.ts', () => ({
  ...real,
  listValues: async () => ({ own: [{ name: 'runner', type: 'str', value: 'pc' }] }),
  getRunners: async () => [
    { label: 'pc', registered: true, online: true },
    { label: 'laptop', registered: true, online: false },
    { label: 'revoked', registered: true, revoked: true },
    { label: 'unknown', registered: false },
  ],
  putValue: async (...args: unknown[]) => {
    writes.push(args)
  },
}))
const { default: DefaultRunner } = await import('@/features/settings/ui/sections/DefaultRunner.svelte')
const tick = () => new Promise((resolve) => setTimeout(resolve, 0))
test('default runner uses registered choices and preserves ordered fallback runners', async () => {
  const target = document.createElement('div')
  document.body.append(target)
  const app = mount(DefaultRunner, { target })
  try {
    await tick()
    flushSync()
    expect(target.querySelector('input[type=text]')).toBeNull()
    const trigger = target.querySelector('button.picker') as HTMLButtonElement
    trigger.click()
    await tick()
    flushSync()
    const opts = [...target.querySelectorAll('[role="option"]')]
    expect(opts.map((o) => o.textContent?.trim())).toEqual(['+ ещё устройство (запасное)', 'laptop (офлайн)'])
    ;(opts[1] as HTMLButtonElement).click()
    flushSync()
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await tick()
    expect(writes[0]).toEqual(['workspace', 0, 'runner', 'str', 'pc,laptop'])
  } finally {
    await unmount(app)
    target.remove()
  }
})
