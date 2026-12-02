// Какие срезы догружать, когда открыта не журнал, а карта, календарь или вкладка с полным каталогом.
import { ensureAllAttachments } from '@/entities/attachment'
import { ensureAllNotes } from '@/entities/note'
import { questWatch, REST_QUEST_SLICES } from '@/entities/quest'

export const NOTE_VIEWS = new Set(['notes', 'graph', 'hooks', 'templates', 'attachments'])

export function watchOpenContent(view: string, rememberNotes: () => void) {
  questWatch('browse', view === 'calendar' || view === 'graph' ? REST_QUEST_SLICES : [])
  if (NOTE_VIEWS.has(view)) void ensureAllNotes().then(rememberNotes)
  if (view === 'attachments') void ensureAllAttachments()
}
