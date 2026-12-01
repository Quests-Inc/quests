import { continuePhrase, extractFacts, summarizeSelection } from '@/shared/api/llm.ts'
import { dismissToast, toast, toastDone, toastProgress } from '@/shared/lib/toasts.svelte.ts'
import { textSuggestOn, textSuggestWords } from '@/shared/model/textSuggest.svelte.ts'

import { continuationContext } from './textContext.ts'

type Kind = 'sum' | 'facts'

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
    toastProgress(TOAST, kind === 'sum' ? 'Суммаризирую…' : 'Извлекаю факты…')
  }

  function finish(ticket: number, start: number, end: number, base: string, text: string, kind: Kind) {
    if (ticket !== seq) return
    substitute(start, end, base, text)
    hold = { start, end, base, text, kind, pending: false }
    busy = false
    toastDone(TOAST, kind === 'sum' ? 'Суммаризация готова' : 'Факты извлечены')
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
      const res = kind === 'sum' ? await summarizeSelection(source) : await extractFacts(source)
      const text = (res.text || '').trim()
      if (!text) {
        fail(ticket, 'Модель ничего не вернула')
        return
      }
      finish(ticket, a, b, base, text, kind)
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
    void (kind === 'sum' ? summarizeSelection(source) : extractFacts(source))
      .then((res) => {
        const text = (res.text || '').trim()
        if (!text) {
          fail(ticket, 'Модель ничего не вернула')
          return
        }
        finish(ticket, start, end, base, text, kind)
      })
      .catch((e) => {
        fail(ticket, e instanceof Error ? e.message : String(e))
      })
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
