import { describe, expect, test } from 'bun:test'

import { continuationContext } from '../../src/pages/notes/model/textContext.ts'

const prev = 'Лимон и краситель не умножаются.\n\nСпеции масштабируются вместе с мукой, потому что '

describe('continuationContext', () => {
  test('берёт предыдущий абзац и оборванную фразу', () => {
    const ctx = continuationContext(prev, prev.length)
    expect(ctx).toContain('Лимон и краситель')
    expect(ctx?.endsWith('потому что ')).toBe(true)
  })

  test('молчит после законченной фразы и внутри кода', () => {
    const done = 'Главы уже защищены.'
    expect(continuationContext(done, done.length)).toBeNull()
    const code = 'До\n```\nстрока '
    expect(continuationContext(code, code.length)).toBeNull()
  })

  test('т.е. ещё не конец фразы', () => {
    const phrase = 'Срок сдачи перенесли, т.е. '
    expect(continuationContext(phrase, phrase.length)?.endsWith('т.е. ')).toBe(true)
  })

  test('не продолжает, если после каретки в абзаце есть текст', () => {
    const mid = 'Начало фразы и хвост абзаца.'
    expect(continuationContext(mid, 'Начало '.length)).toBeNull()
  })
})
