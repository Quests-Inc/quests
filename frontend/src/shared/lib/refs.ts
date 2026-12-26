/** Tokens agents already paste: note=12, quest=23, … */

export const REF_RE = /\b(note|quest|questline|step|attachment|template|event|repo)=(\d+)\b/g

/** A note token may name a piece: `note=12#light` or a table row `note=12#spell/classes`. The whole token is one link.
 * A repo token may name a path inside it: `repo=5/deploy/docker/Dockerfile` (git-path characters only). */
export const REF_LINK_RE =
  /\b(?:(note)=(\d+)(#[a-z][a-z0-9_-]{0,63}(?:\/[a-z][a-z0-9_-]{0,63})?)?|(repo)=(\d+)(\/[A-Za-z0-9._/@+-]+)?|(quest|questline|step|attachment|template|event)=(\d+))\b/g

export const REF_KINDS = ['note', 'quest', 'questline', 'step', 'attachment', 'template', 'event', 'repo']

export function parseRefs(text: string): { kind: string; id: number }[] {
  const seen = new Set()
  const out = []
  const src = String(text || '')
  for (const m of src.matchAll(REF_RE)) {
    const kind = m[1]
    const id = Number(m[2])
    const key = `${kind}=${id}`
    if (!id || seen.has(key)) continue
    seen.add(key)
    out.push({ kind, id })
  }
  return out
}

export function refHref(kind: string, id: number) {
  return `?${kind}=${id}`
}

function escapeHtml(s: string) {
  return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

function escapeAttr(s: string) {
  return String(s).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/'/g, '&#39;').replace(/</g, '&lt;')
}

/** Plain text with journal refs → HTML (escaped text + `<a class="md-ref">`). */
export function renderRefTextHtml(source: string, opts: { labels?: Record<string, string> } = {}) {
  const labels = opts.labels || {}
  const text = String(source ?? '')
  if (!text) return ''
  let out = ''
  let lastIndex = 0
  const re = new RegExp(REF_LINK_RE.source, REF_LINK_RE.flags)
  for (const m of text.matchAll(re)) {
    const idx = m.index ?? 0
    if (idx > lastIndex) out += escapeHtml(text.slice(lastIndex, idx))
    const kind = m[1] || m[4] || m[7]
    const id = m[2] || m[5] || m[8]
    const fragment = m[3] || ''
    const full = m[0]
    let label = fragment ? full : labels[`${kind}:${id}`] || full
    let href = refHref(kind, Number(id)) + fragment
    if (kind === 'repo') {
      const path = m[6] || ''
      if (path) {
        label = (labels[`repo:${id}`] || `repo=${id}`) + path
        href += `&path=${encodeURIComponent(path.slice(1))}`
      }
    }
    out += `<a href="${escapeAttr(href)}" class="md-ref">${escapeHtml(label)}</a>`
    lastIndex = idx + full.length
  }
  if (lastIndex < text.length) out += escapeHtml(text.slice(lastIndex))
  return out
}

export function parseRefHref(href: string) {
  // Only application-relative query links navigate entities; an external URL
  // may coincidentally have a note/quest query parameter.
  if (!href.startsWith('?') && !href.startsWith('/?')) return null
  try {
    const u = new URL(href, 'http://local')
    for (const kind of REF_KINDS) {
      const raw = u.searchParams.get(kind)
      if (!raw) continue
      const id = Number(raw)
      if (Number.isFinite(id) && id > 0) {
        if (kind === 'note') {
          const fragment = decodeURIComponent(u.hash.replace(/^#/, ''))
          if (fragment && /^[a-z][a-z0-9_-]{0,63}(?:\/[a-z][a-z0-9_-]{0,63})?$/.test(fragment))
            return { kind, id, fragment }
          return { kind, id }
        }
        if (kind === 'repo') {
          const path = u.searchParams.get('path') || ''
          if (path) return { kind, id, path }
          return { kind, id }
        }
        return { kind, id }
      }
    }
  } catch {
    /* ignore */
  }
  return null
}
