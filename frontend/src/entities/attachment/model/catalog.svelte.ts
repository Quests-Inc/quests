// Снимок GET /api/attachments для списка на вкладке. Живые флаги WebDAV лежат отдельно, в кэше владельца.
import type { AttachmentView } from '@/shared/api/knowledge_http.gen'

import { flattenAttachmentIndex, onAttachmentList } from './attachmentCache.ts'

export type AttachmentIndex = Record<string, Record<string, AttachmentView[]>>

export const attachmentCatalog = $state({ index: null as AttachmentIndex | null })

/** Transcripts the player can open. The note screen is destroyed on a tab change, so this
 * outlives it: a recognition this session stays visible when the notes tab comes back. */
export const attachmentTranscripts = $state<Record<number, string>>({})

function syncTranscriptMemory(index: AttachmentIndex | null) {
  const seen = new Set<number>()
  for (const a of flattenAttachmentIndex(index)) {
    const id = Number(a.id)
    if (!Number.isFinite(id)) continue
    seen.add(id)
    if (a.transcript) attachmentTranscripts[id] = a.transcript
    else delete attachmentTranscripts[id]
  }
  for (const key of Object.keys(attachmentTranscripts)) {
    const id = Number(key)
    if (!seen.has(id)) delete attachmentTranscripts[id]
  }
}

export function setAttachmentIndex(index: AttachmentIndex | null) {
  attachmentCatalog.index = index
  syncTranscriptMemory(index)
}

/** A recognition finished: keep the text for the player even after the note screen unmounts. */
export function rememberTranscript(id: number, text: string) {
  const transcript = text.trim()
  if (!transcript) {
    delete attachmentTranscripts[id]
  } else {
    attachmentTranscripts[id] = transcript
  }
  const index = attachmentCatalog.index
  if (!index) return
  for (const bucket of Object.values(index)) {
    for (const rows of Object.values(bucket || {})) {
      for (const row of rows || []) {
        if (Number(row.id) === id) row.transcript = transcript || undefined
      }
    }
  }
}

export function clearAttachmentIndex() {
  attachmentCatalog.index = null
}

// Файлы открытого квеста (заметки, квестлайна) попадают в подписи ссылок, не дожидаясь вкладки «Вложения».
onAttachmentList((type, id, rows) => {
  const index = attachmentCatalog.index ?? {}
  const bucket = { ...(index[type] || {}) }
  bucket[String(id)] = rows
  attachmentCatalog.index = { ...index, [type]: bucket }
  for (const row of rows || []) {
    const rid = Number(row.id)
    if (!Number.isFinite(rid)) continue
    if (row.transcript) attachmentTranscripts[rid] = row.transcript
  }
})
