const mentionKinds = ['quest', 'step', 'questline', 'note', 'attachment', 'template', 'script', 'event'] as const

/** `@quest=хвост` scopes the existing suggestions to that kind; the tail is the search text.
 * A plain `@` stays unscoped. */
export function mentionScope(query: string): { types: string[] | null; q: string } {
  const eq = query.indexOf('=')
  if (eq <= 0) return { types: null, q: query }
  const kind = query.slice(0, eq)
  if (!(mentionKinds as readonly string[]).includes(kind)) return { types: null, q: query }
  return { types: [kind], q: query.slice(eq + 1) }
}

/** `@partial` token ending at `caret` in `text`, or null if caret isn't inside one. */
export function activeMentionToken(text: any, caret: number) {
  const upto = text.slice(0, caret)
  const m = upto.match(/@([^\s@]*)$/)
  if (!m) return null
  return { query: m[1], start: caret - m[0].length }
}

/** Replace the `@query` token with `kind=id ` (space after, cursor lands there). */
export function applyMention(text: any, token: { start: number; query: any }, item: { kind: any; id: any }) {
  const tagEnd = token.start + 1 + token.query.length
  const before = text.slice(0, token.start)
  const after = text.slice(tagEnd)
  const tag = `${item.kind}=${item.id}`
  return { text: `${before}${tag} ${after}`, caret: before.length + tag.length + 1 }
}
