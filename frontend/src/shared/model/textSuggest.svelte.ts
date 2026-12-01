/** Подсказка продолжения в заметке. Выключенное состояние и длина живут в браузере, не на сервере. */

const KEY = 'quests.text-suggest'
const WORDS_KEY = 'quests.text-suggest-words'
const WORDS_MIN = 1
const WORDS_MAX = 8
const WORDS_DEFAULT = 3

function read() {
  try {
    return localStorage.getItem(KEY) !== '0'
  } catch {
    return true
  }
}

function readWords() {
  try {
    const n = Number(localStorage.getItem(WORDS_KEY))
    if (!Number.isInteger(n) || n < WORDS_MIN || n > WORDS_MAX) return WORDS_DEFAULT
    return n
  } catch {
    return WORDS_DEFAULT
  }
}

let on = $state(read())
let words = $state(readWords())

export function textSuggestOn() {
  return on
}

export function setTextSuggestOn(value: boolean) {
  on = value
  try {
    localStorage.setItem(KEY, value ? '1' : '0')
  } catch {
    /* private mode */
  }
}

export function textSuggestWords() {
  return words
}

export function setTextSuggestWords(value: number) {
  const n = Math.min(WORDS_MAX, Math.max(WORDS_MIN, Math.round(value) || WORDS_DEFAULT))
  words = n
  try {
    localStorage.setItem(WORDS_KEY, String(n))
  } catch {
    /* private mode */
  }
}
