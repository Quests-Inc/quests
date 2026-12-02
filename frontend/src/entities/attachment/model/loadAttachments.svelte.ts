// Полный индекс вложений — только вкладка «Вложения».
// Карточка открытого квеста сама спрашивает свои файлы и кладёт их в кеш владельца.
import { listAllAttachments } from '@/shared/api/attachments.ts'

import { clearAttachmentLists } from './attachmentCache.ts'
import { clearAttachmentIndex, setAttachmentIndex } from './catalog.svelte.ts'

export const attachmentHold = $state({ ready: false })

let flight: Promise<void> | null = null

export async function ensureAllAttachments() {
  if (attachmentHold.ready) return
  if (flight) return flight
  flight = listAllAttachments()
    .then((index) => {
      setAttachmentIndex(index && typeof index === 'object' ? index : null)
      attachmentHold.ready = true
    })
    .finally(() => {
      flight = null
    })
  return flight
}

export async function reloadAttachments() {
  attachmentHold.ready = false
  await ensureAllAttachments()
}

export function resetAttachmentCache() {
  attachmentHold.ready = false
  flight = null
  clearAttachmentIndex()
  clearAttachmentLists()
}
