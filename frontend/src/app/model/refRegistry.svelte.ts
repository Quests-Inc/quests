// Tells the shared link widgets what the app knows: the icon of every entity (refIcons) and the card a hover shows (refPreview).
// Called once from App; both registries follow the catalogs.
// Demand goes the other way: texts on screen name refs, the catalogs fetch them (closed quests, missing notes).
import { watchNoteIds } from '@/entities/note'
import { ensureQuestIds } from '@/entities/quest'
import { bindRefDemand } from '@/shared/lib/refDemand.ts'
import { refIconStore } from '@/shared/lib/refIcons.svelte.ts'
import { setRefPreviewProvider } from '@/shared/lib/refPreview.ts'

import { buildRefIcons, buildRefPreview } from './refLabels.ts'

type Catalogs = Parameters<typeof buildRefIcons>[0] & Parameters<typeof buildRefPreview>[0]

export function bindRefRegistries(get: () => Catalogs & { labels: Record<string, string> }) {
  $effect(() => {
    refIconStore.map = buildRefIcons(get())
  })
  $effect(() => {
    const c = get()
    setRefPreviewProvider(buildRefPreview(c), (k) => c.labels[k])
    return () => setRefPreviewProvider(null)
  })
  // Спрос текстов на догрузку упомянутых сущностей: привязка сразу, чтобы эффекты
  // смонтированных ниже текстов её застали; отвязка — вместе с владельцем реестров.
  const unbindDemand = bindRefDemand((refs) => {
    const questIds = refs.flatMap((ref) => (ref.kind === 'quest' ? [ref.id] : []))
    if (questIds.length) void ensureQuestIds(questIds).catch(() => {})
    const noteIds = refs.flatMap((ref) => (ref.kind === 'note' ? [ref.id] : []))
    if (noteIds.length) watchNoteIds(noteIds)
  })
  $effect(() => unbindDemand)
}
