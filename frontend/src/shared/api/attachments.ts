import { serverLimits } from '@/shared/lib/serverLimits.ts'
import { assertUploadSize } from '@/shared/lib/uploadLimit.ts'

import { onUnauthorized, UnauthorizedError, BASE, request } from './http.ts'
import type { AttachmentRevisions, AttachmentView } from './knowledge_http.gen'

export type UploadOptions = {
  /** 0..100 while the body is sent; null once the server is scanning and storing it. */
  onProgress?: (pct: number | null) => void
  retries?: number
}

const RETRYABLE_STATUS = new Set([502, 503, 504])
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

function postFormOnce(url: string, body: FormData, onProgress?: (pct: number | null) => void): Promise<Response> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', url)
    xhr.withCredentials = true
    xhr.responseType = 'text'
    xhr.timeout = 30 * 60 * 1000
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress?.(Math.min(100, Math.round((e.loaded / e.total) * 100)))
    }
    xhr.upload.onload = () => onProgress?.(null)
    xhr.onload = () => {
      if (xhr.status === 0) {
        reject(new TypeError('network error'))
        return
      }
      const headers = new Headers()
      const ctype = xhr.getResponseHeader('Content-Type')
      if (ctype) headers.set('Content-Type', ctype)
      resolve(new Response(xhr.responseText, { status: xhr.status, headers }))
    }
    xhr.onerror = () => reject(new TypeError('network error'))
    xhr.ontimeout = () => reject(new TypeError('upload timed out'))
    xhr.send(body)
  })
}

async function postForm(
  url: string,
  body: FormData,
  opts: UploadOptions & { alreadySaved?: () => Promise<unknown | null> } = {}
) {
  const retries = opts.retries ?? 2
  let sentAll = false
  for (let attempt = 0; ; attempt++) {
    let res: Response | null = null
    let netErr: unknown = null
    try {
      res = await postFormOnce(url, body, (pct) => {
        if (pct === null) sentAll = true
        opts.onProgress?.(pct)
      })
    } catch (e) {
      netErr = e
    }
    const retryable = netErr != null || (res != null && RETRYABLE_STATUS.has(res.status))
    if (!retryable || attempt >= retries) {
      if (netErr != null) {
        throw new Error('Не удалось отправить файл: соединение оборвалось', { cause: netErr })
      }
      return readUpload(res!)
    }
    // All bytes already left the browser: check whether the server stored the file before the proxy dropped.
    // Skip on explicit 503 (e.g. virus scanner unavailable before anything was stored).
    if (sentAll && opts.alreadySaved && (netErr != null || (res != null && res.status !== 503))) {
      const saved = await opts.alreadySaved().catch((): null => null)
      if (saved) {
        opts.onProgress?.(100)
        return saved
      }
    }
    await sleep(500 * (attempt + 1))
  }
}

export type RevisionConfirmPayload = {
  detail: string
  confirmation_required: true
  reasons: string[]
  current_size: number
  new_size: number
  current_mime: string
  new_mime: string
  size_ratio: number
}

export class RevisionConfirmError extends Error {
  payload: RevisionConfirmPayload
  constructor(payload: RevisionConfirmPayload) {
    super(payload.detail || 'Требуется подтверждение новой версии')
    this.name = 'RevisionConfirmError'
    this.payload = payload
  }
}

async function readUpload(res: Response) {
  if (res.status === 401) {
    if (onUnauthorized) onUnauthorized()
    throw new UnauthorizedError()
  }
  const text = await res.text()
  let data = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      if (res.status === 413) {
        const mb = serverLimits.upload_bytes / (1024 * 1024)
        throw new Error(`Файл больше лимита сервера (${Number.isInteger(mb) ? mb : mb.toFixed(1)} МБ)`)
      }
      throw new Error(res.ok ? 'Ответ не JSON' : `HTTP ${res.status}`)
    }
  }
  if (!res.ok) {
    if (res.status === 409 && data?.confirmation_required) {
      throw new RevisionConfirmError(data as RevisionConfirmPayload)
    }
    const detail = data?.detail ?? res.statusText
    throw new Error(typeof detail === 'string' ? detail : JSON.stringify(detail))
  }
  return data
}

function recentlySaved(
  rows: AttachmentView[],
  file: File | Blob,
  excludeIds: ReadonlySet<number>
): AttachmentView | null {
  const name = (file as File).name
  const cutoff = Date.now() - 2 * 60 * 1000
  return (
    rows.find(
      (a) =>
        !excludeIds.has(a.id) &&
        (!name || a.filename === name) &&
        a.size_bytes === file.size &&
        Date.parse(a.uploaded_at) >= cutoff
    ) ?? null
  )
}

function ownerAttachmentsPath(ownerType: string, ownerId: number, attachmentId?: number | null) {
  const seg =
    ownerType === 'workspace'
      ? 'workspaces'
      : ownerType === 'questline'
        ? 'questlines'
        : ownerType === 'note'
          ? 'notes'
          : ownerType === 'event'
            ? 'events'
            : 'quests'
  const base = `/api/${seg}/${ownerId}/attachments`
  return attachmentId == null ? base : `${base}/${attachmentId}`
}

export function listAttachments(ownerType: string, ownerId: number, { stat = true } = {}) {
  const path = ownerAttachmentsPath(ownerType, ownerId)
  return request<AttachmentView[]>(stat ? path : `${path}?stat=0`)
}

/** All attachment metadata, grouped `{ quest: { [id]: [] }, questline: { … }, note: { … } }`.
 * Default skips WebDAV Stat — cheap enough to run on every journal load. */
export function listAllAttachments({ stat = false } = {}) {
  return request<Record<string, Record<string, AttachmentView[]>>>(
    stat ? '/api/attachments?stat=1' : '/api/attachments'
  )
}

export function attachmentDownloadUrl(
  ownerType: string,
  ownerId: number,
  attachmentId: number,
  revision: number | string | null = null
) {
  const base = ownerAttachmentsPath(ownerType, ownerId, attachmentId)
  if (revision == null || revision === '') return base
  return `${base}?revision=${encodeURIComponent(String(revision))}`
}

export async function uploadAttachment(
  ownerType: string,
  ownerId: number,
  file: File | Blob,
  comment = '',
  opts: UploadOptions = {}
) {
  assertUploadSize(file)
  const body = new FormData()
  body.append('file', file)
  if (comment) body.append('comment', comment)
  const path = ownerAttachmentsPath(ownerType, ownerId)
  // Snapshot existing attachment IDs before uploading so a failed retry can
  // never falsely match an older file with the same name and size (R15).
  let beforeIds: Set<number> | null = null
  try {
    const existing = await listAttachments(ownerType, ownerId, { stat: false })
    beforeIds = new Set((existing || []).map((a) => a.id))
  } catch {
    beforeIds = null
  }
  return postForm(`${BASE}${path}`, body, {
    ...opts,
    alreadySaved: async () => {
      if (!beforeIds) return null
      return recentlySaved(await listAttachments(ownerType, ownerId), file, beforeIds)
    },
  })
}

/** Upload a new revision of an existing attachment (becomes current). */
export async function uploadAttachmentRevision(
  ownerType: string,
  ownerId: number,
  attachmentId: number,
  file: File | Blob,
  comment = '',
  opts: UploadOptions & { confirm?: boolean } = {}
) {
  assertUploadSize(file)
  const body = new FormData()
  body.append('file', file)
  if (comment) body.append('comment', comment)
  if (opts.confirm) body.append('confirm', '1')
  const path = ownerAttachmentsPath(ownerType, ownerId, attachmentId)
  const before = await listAttachmentRevisions(ownerType, ownerId, attachmentId)
    .then((d) => d.current_revision)
    .catch(() => 1)
  const url = opts.confirm ? `${BASE}${path}/revisions?confirm=1` : `${BASE}${path}/revisions`
  return postForm(url, body, {
    ...opts,
    alreadySaved: async () => {
      const data = await listAttachmentRevisions(ownerType, ownerId, attachmentId)
      const name = (file as File).name
      const cutoff = Date.now() - 2 * 60 * 1000
      const hit = data.revisions?.find(
        (rev) =>
          rev.revision > before &&
          (!name || rev.filename === name) &&
          rev.size_bytes === file.size &&
          Date.parse(rev.uploaded_at) >= cutoff
      )
      if (!hit) return null
      return listAttachments(ownerType, ownerId).then((rows) => rows.find((row) => row.id === attachmentId) ?? null)
    },
  })
}

export function listAttachmentRevisions(ownerType: string, ownerId: number, attachmentId: number) {
  return request<AttachmentRevisions>(`${ownerAttachmentsPath(ownerType, ownerId, attachmentId)}/revisions`)
}

export function setAttachmentCurrentRevision(
  ownerType: string,
  ownerId: number,
  attachmentId: number,
  revision: number | string | null
) {
  return request(ownerAttachmentsPath(ownerType, ownerId, attachmentId), {
    method: 'PATCH',
    body: JSON.stringify({ current_revision: revision }),
  })
}

export function updateAttachmentComment(ownerType: string, ownerId: number, attachmentId: number, comment: string) {
  return request(ownerAttachmentsPath(ownerType, ownerId, attachmentId), {
    method: 'PATCH',
    body: JSON.stringify({ comment }),
  })
}

export function setAttachmentHidden(ownerType: string, ownerId: number, attachmentId: number, hidden: boolean) {
  return request(ownerAttachmentsPath(ownerType, ownerId, attachmentId), {
    method: 'PATCH',
    body: JSON.stringify({ hidden: !!hidden }),
  })
}

export function deleteAttachment(ownerType: string, ownerId: number, attachmentId: number) {
  return request(ownerAttachmentsPath(ownerType, ownerId, attachmentId), {
    method: 'DELETE',
  })
}

export function deleteAttachmentRevision(
  ownerType: string,
  ownerId: number,
  attachmentId: number,
  revision: number | string | null
) {
  return request(`${ownerAttachmentsPath(ownerType, ownerId, attachmentId)}/revisions/${revision}`, {
    method: 'DELETE',
  })
}

export function pruneAttachmentRevisions(ownerType: string, ownerId: number, attachmentId: number) {
  return request<{ deleted: number }>(`${ownerAttachmentsPath(ownerType, ownerId, attachmentId)}/revisions`, {
    method: 'DELETE',
  })
}

/** Small inert snippets; preview failures stay local to the card, without toast spam. */
export async function getAttachmentPreview(
  id: number,
  revision: number,
  signal: AbortSignal
): Promise<{ kind: string; text: string }> {
  const response = await fetch(`${BASE}/api/attachments/${id}/preview?revision=${revision}`, {
    credentials: 'same-origin',
    signal,
  })
  if (response.status === 401) onUnauthorized?.()
  if (!response.ok) throw new Error(`Preview HTTP ${response.status}`)
  return response.json()
}

/** A workspace file with no quest/note owner. It outlives the board that displays it. */
export async function uploadUnboundAttachment(file: File, opts: UploadOptions = {}) {
  assertUploadSize(file)
  const body = new FormData()
  body.append('file', file)
  return (await postForm(`${BASE}/api/attachments`, body, { retries: 1, ...opts })) as AttachmentView
}
