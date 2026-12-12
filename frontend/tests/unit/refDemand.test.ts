import { expect, test } from 'bun:test'

import { bindRefDemand, reportRefs } from '@/shared/lib/refDemand.ts'

const tick = () => new Promise((resolve) => setTimeout(resolve, 0))

test('reportRefs отдаёт обработчику ссылки из текста, сливая вызовы за тик в один', async () => {
  const calls: { kind: string; id: number }[][] = []
  const unbind = bindRefDemand((refs) => calls.push(refs))
  reportRefs('Смотри quest=5 и note=3, ещё раз quest=5')
  reportRefs('А ещё quest=7 и repo=2')
  await tick()
  expect(calls).toEqual([
    [
      { kind: 'quest', id: 5 },
      { kind: 'note', id: 3 },
      { kind: 'quest', id: 7 },
      { kind: 'repo', id: 2 },
    ],
  ])
  reportRefs('Пустой текст без ссылок')
  await tick()
  expect(calls.length).toBe(1)
  unbind()
})
