import { expect, test } from 'bun:test'

import { createTextAssist } from '@/pages/notes/model/textAssist.svelte.ts'

import { inRoot } from './root.svelte.ts'

test('заблокированный редактор не показывает подсказку', () => {
  const stop = inRoot(() => {
    const assist = createTextAssist({
      getText: () => 'незаконченная фраза',
      setText: () => {},
      getEl: () => null,
      blocked: () => true,
      noteId: () => 1,
    })
    assist.schedule()
    expect(assist.ghost).toBe('')
  })
  stop()
})
