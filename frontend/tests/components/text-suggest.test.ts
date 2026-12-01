import { expect, test } from 'bun:test'

import {
  setTextSuggestOn,
  setTextSuggestWords,
  textSuggestOn,
  textSuggestWords,
} from '@/shared/model/textSuggest.svelte.ts'

test('подсказка продолжения и её длина живут в браузере', () => {
  setTextSuggestOn(false)
  expect(textSuggestOn()).toBe(false)
  expect(localStorage.getItem('quests.text-suggest')).toBe('0')
  setTextSuggestOn(true)
  expect(textSuggestOn()).toBe(true)

  setTextSuggestWords(2)
  expect(textSuggestWords()).toBe(2)
  expect(localStorage.getItem('quests.text-suggest-words')).toBe('2')
  setTextSuggestWords(0)
  expect(textSuggestWords()).toBe(3)
  setTextSuggestWords(9)
  expect(textSuggestWords()).toBe(8)
})
