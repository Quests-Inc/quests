/** Окно для подсказки: предыдущий абзац и начало текущего, не длиннее 800 знаков.
 * Пусто, когда просить модель не нужно. */

const LIMIT = 800

export function continuationContext(text: string, caret: number): string | null {
  if (caret < 0 || caret > text.length) return null
  if (inFence(text, caret) || inMath(text, caret) || inToken(text, caret)) return null
  const rest = text.slice(caret).split(/\n\s*\n/)[0] ?? ''
  if (rest.trim() !== '') return null
  const left = text.slice(0, caret).trimEnd()
  if (sentenceClosed(left)) return null
  const parts = text.slice(0, caret).split(/\n\s*\n/)
  const current = parts.pop() ?? ''
  const prev = (parts.pop() ?? '').trim()
  let window = (prev ? `${prev}\n\n` : '') + current
  const chars = [...window]
  if (chars.length > LIMIT) window = chars.slice(chars.length - LIMIT).join('')
  if ([...window.trim()].length < 8) return null
  return window
}

function sentenceClosed(left: string) {
  if (!/[.!?…]$/.test(left)) return false
  if (/(?:^|\s)(?:т\.?\s?е|др|г|см|рис|стр|им|ул)\.$/i.test(left)) return false
  return true
}

function inFence(text: string, caret: number) {
  return (text.slice(0, caret).match(/^```/gm)?.length ?? 0) % 2 === 1
}

function inMath(text: string, caret: number) {
  return (text.slice(0, caret).match(/\$\$/g)?.length ?? 0) % 2 === 1
}

function inToken(text: string, caret: number) {
  const left = text.slice(0, caret)
  return /@[^\s@]*$/.test(left) || /\{\{[^}\n]*$/.test(left)
}
