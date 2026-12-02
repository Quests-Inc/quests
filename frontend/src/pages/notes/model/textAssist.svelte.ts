import {
  continuePhrase,
  emphasizeWords,
  extractFacts,
  labelLines,
  summarizeSelection,
  tickCode,
} from '@/shared/api/llm.ts'
import { dismissToast, toast, toastDone, toastProgress } from '@/shared/lib/toasts.svelte.ts'
import { textSuggestOn, textSuggestWords } from '@/shared/model/textSuggest.svelte.ts'

import { continuationContext } from './textContext.ts'

type Kind = 'sum' | 'facts' | 'marks' | 'keys' | 'code' | 'all'

type Hold = { start: number; end: number; base: string; text: string; kind: Kind; pending: boolean }

const TOAST = 'text-assist'

/** Черновик на выделении и серая подсказка продолжения. Кеш подсказки — один и умирает вместе с заметкой. */
export function createTextAssist(opts: {
  getText: () => string
  setText: (value: string) => void
  getEl: () => HTMLTextAreaElement | null
  blocked: () => boolean
  noteId: () => number | null
}) {
  let hold = $state<Hold | null>(null)
  let busy = $state(false)
  let ghost = $state('')
  let timer = 0
  let seq = 0
  let cache: { key: string; text: string } | null = null
  let seenNote: number | null = null

  $effect(() => {
    const onSel = () => {
      const ta = opts.getEl()
      if (ta && document.activeElement === ta) schedule()
    }
    document.addEventListener('selectionchange', onSel)
    return () => {
      document.removeEventListener('selectionchange', onSel)
      window.clearTimeout(timer)
    }
  })

  function resetNote() {
    const id = opts.noteId()
    if (id === seenNote) return
    seenNote = id
    seq++
    hold = null
    busy = false
    ghost = ''
    cache = null
    window.clearTimeout(timer)
    dismissToast(TOAST)
  }

  function substitute(start: number, end: number, base: string, text: string) {
    const next = base.slice(0, start) + text + base.slice(end)
    if (opts.getText() !== next) opts.setText(next)
  }

  function begin(kind: Kind) {
    busy = true
    ghost = ''
    toastProgress(TOAST, progressText(kind))
  }

  function finish(ticket: number, start: number, end: number, base: string, text: string, kind: Kind, note = '') {
    if (ticket !== seq) return
    substitute(start, end, base, text)
    hold = { start, end, base, text, kind, pending: false }
    busy = false
    toastDone(TOAST, note || doneText(kind))
  }

  function fail(ticket: number, message: string) {
    if (ticket !== seq) return
    const base = hold?.base
    hold = null
    busy = false
    if (base != null && opts.getText() !== base) opts.setText(base)
    toastDone(TOAST, message, 'error')
  }

  async function run(kind: Kind, range?: { a: number; b: number }) {
    resetNote()
    if (opts.blocked() || busy) return
    const base = opts.getText()
    const ta = opts.getEl()
    const start = range?.a ?? ta?.selectionStart ?? 0
    const end = range?.b ?? ta?.selectionEnd ?? start
    const source = base.slice(Math.min(start, end), Math.max(start, end)).trim()
    if ([...source].length < 20) {
      toast('Выделите хотя бы фразу', { kind: 'error' })
      return
    }
    const a = Math.min(start, end)
    const b = Math.max(start, end)
    const ticket = ++seq
    hold = { start: a, end: b, base, text: '', kind, pending: true }
    begin(kind)
    try {
      const res = await ask(kind, source)
      const text = (res.text || '').trim()
      if (!text) {
        fail(ticket, 'Модель ничего не вернула')
        return
      }
      finish(ticket, a, b, base, text, kind, res.note)
    } catch (e) {
      fail(ticket, e instanceof Error ? e.message : String(e))
    }
  }

  function apply() {
    if (!hold || busy) return
    hold = null
    ghost = ''
    cache = null
  }

  function cancel() {
    if (!hold && !busy) return
    const pending = busy
    const base = hold?.base
    seq++
    hold = null
    busy = false
    if (base != null && opts.getText() !== base) opts.setText(base)
    if (pending) dismissToast(TOAST)
  }

  function regen() {
    if (!hold || busy) return
    const { start, end, base, kind } = hold
    const source = base.slice(start, end).trim()
    const ticket = ++seq
    begin(kind)
    void ask(kind, source)
      .then((res) => {
        const text = (res.text || '').trim()
        if (!text) {
          fail(ticket, 'Модель ничего не вернула')
          return
        }
        finish(ticket, start, end, base, text, kind, res.note)
      })
      .catch((e) => {
        fail(ticket, e instanceof Error ? e.message : String(e))
      })
  }

  function progressText(kind: Kind) {
    if (kind === 'sum') return 'Суммаризирую…'
    if (kind === 'facts') return 'Извлекаю факты…'
    if (kind === 'keys') return 'Выделяю слова…'
    if (kind === 'code') return 'Ищу код…'
    if (kind === 'all') return 'Размечаю…'
    return 'Размечаю строки…'
  }

  function doneText(kind: Kind) {
    if (kind === 'sum') return 'Суммаризация готова'
    if (kind === 'facts') return 'Факты извлечены'
    if (kind === 'keys') return 'Слова выделены'
    if (kind === 'code') return 'Код размечен'
    if (kind === 'all') return 'Разметка готова'
    return 'Метки готовы'
  }

  async function ask(kind: Kind, source: string) {
    if (kind === 'sum') return { text: (await summarizeSelection(source)).text || '', note: '' }
    if (kind === 'facts') return { text: (await extractFacts(source)).text || '', note: '' }
    if (kind === 'keys') {
      const res = await emphasizeWords(source)
      const note = res.spans ? `Выделено фрагментов: ${res.spans}` : 'Ни одно слово не набрало уверенности'
      return { text: res.text || '', note }
    }
    if (kind === 'code') {
      const res = await tickCode(source)
      const note = res.spans ? `В кавычки: ${res.spans}` : 'Код в тексте не нашёлся'
      return { text: res.text || '', note }
    }
    if (kind === 'all') {
      const lines = await labelLines(source)
      const code = await tickCode(lines.text || source)
      const words = await emphasizeWords(code.text || lines.text || source)
      const bits = [
        lines.headings ? `${lines.headings} заг.` : '',
        lines.items ? `${lines.items} пункт.` : '',
        words.spans ? `${words.spans} жирн.` : '',
        code.spans ? `${code.spans} код` : '',
      ].filter(Boolean)
      return {
        text: words.text || code.text || lines.text || '',
        note: bits.length ? bits.join(', ') : 'Разметка ничего не изменила',
      }
    }
    const res = await labelLines(source)
    const bits = [res.headings ? `${res.headings} заг.` : '', res.items ? `${res.items} пункт.` : ''].filter(Boolean)
    return { text: res.text || '', note: bits.length ? `Метки: ${bits.join(', ')}` : 'Метки: всё оставлено текстом' }
  }

  function schedule() {
    resetNote()
    window.clearTimeout(timer)
    if (hold || opts.blocked() || !textSuggestOn()) {
      ghost = ''
      return
    }
    const ta = opts.getEl()
    if (!ta || (ta.selectionStart ?? 0) !== (ta.selectionEnd ?? 0)) {
      ghost = ''
      return
    }
    const caret = ta.selectionStart ?? 0
    const ctx = continuationContext(opts.getText(), caret)
    if (!ctx) {
      ghost = ''
      return
    }
    const words = textSuggestWords()
    const key = `${words}:${ctx}`
    if (cache?.key === key) {
      ghost = cache.text
      return
    }
    ghost = ''
    const ticket = ++seq
    timer = window.setTimeout(() => {
      void continuePhrase(ctx, words)
        .then((res) => {
          if (ticket !== seq) return
          const text = (res.text || '').trim()
          cache = { key, text }
          ghost = text
        })
        .catch(() => {
          if (ticket === seq) ghost = ''
        })
    }, 800)
  }

  function ghostPad(prev: string, extra: string) {
    if (/^[,.;:!?…—-]/.test(extra)) return ''
    return prev && !/\s/.test(prev) ? ' ' : ''
  }

  function acceptGhost() {
    const ta = opts.getEl()
    const extra = ghost
    if (!ta || !extra || hold) return
    const caret = ta.selectionStart ?? 0
    const cur = opts.getText()
    const prev = caret > 0 ? cur[caret - 1] : ''
    const pad = ghostPad(prev, extra)
    const next = cur.slice(0, caret) + pad + extra + cur.slice(caret)
    ghost = ''
    cache = null
    opts.setText(next)
    const pos = caret + pad.length + extra.length
    queueMicrotask(() => {
      ta.focus()
      ta.setSelectionRange(pos, pos)
    })
  }

  function onKey(event: KeyboardEvent) {
    if (ghost && event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      ghost = ''
      return true
    }
    if (ghost && event.key === 'Tab' && !event.shiftKey) {
      event.preventDefault()
      acceptGhost()
      return true
    }
    if (hold && event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      cancel()
      return true
    }
    return false
  }

  return {
    get hold() {
      return hold
    },
    get busy() {
      return busy
    },
    get ghost() {
      return ghost
    },
    get anchor() {
      if (!hold) return 0
      return hold.pending ? hold.end : hold.start + hold.text.length
    },
    get painting() {
      if (!hold) return null
      const length = hold.pending ? hold.end - hold.start : hold.text.length
      return length > 0 ? { start: hold.start, length } : null
    },
    run,
    apply,
    cancel,
    regen,
    schedule,
    onKey,
  }
}
