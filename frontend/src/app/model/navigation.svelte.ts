// Навигация приложения: открытая вкладка, выбранный квест / заметка / вложение, центр карты и адресная строка.
// Всё, что «открывает» сущность из интерфейса (ссылки, карта, календарь), проходит здесь, чтобы адрес и выбор не расходились.
import { initialRoute, searchForView as searchForRoute } from '@/app/model/route.ts'
import { takePendingFragment, validNoteHash } from '@/shared/lib/noteFragment.ts'
import { searchOfTarget, type OpenTarget } from '@/shared/lib/openTarget.ts'
import { navigationScope, searchAfterWorkspaceSwitch } from '@/shared/lib/urlSearch.ts'
import { TAB_ORDER, type View } from '@/shared/lib/viewTabs.ts'

export { TAB_ORDER, type View }
export type GraphRoot = { type: 'quest' | 'note' | 'questline' | 'event' | 'attachment' | null; id: number | null }
/** Недавний центр карты (для карточек пустого состояния вкладки «Карта»). */
export type RecentCenter = { kind: 'quest' | 'note'; id: number }

const validId = (id: unknown) => {
  const n = Number(id)
  return Number.isFinite(n) && n > 0 ? n : null
}

export function createNavigation(deps: {
  quests: () => { id: number; questline_id?: number | null; steps?: { id: number }[] }[]
  revealDetail: (tab: 'journal' | 'notes') => void
  revealList: (tab: 'journal' | 'notes') => void
  openTemplate: (id: number) => void
}) {
  let view = $state<View>('journal')
  let navDir = $state(1)
  let noteHistory = $state<number[]>([])
  let noteEntries = $state<number[]>([])
  let noteHistoryIndex = $state(-1)
  let recentNotes = $state<number[]>([])
  let recentCenters = $state<RecentCenter[]>([])
  let centersHydrated = false
  /** Ids the catalog has listed. Null until the first successful load, so a note opened from the address is not dropped early. */
  let knownNoteIds: Set<number> | null = null
  /** Opened and rejected (404/403), even if a stale catalog row is still around. */
  const missingNotes = new Set<number>()
  /** Confirmed by a successful read this session; a later catalog refresh must not drop them. */
  const confirmedNotes = new Set<number>()
  /** The address shows a note that never entered the trail. The next real note overwrites that entry. */
  let danglingMissing = false
  function isMissing(id: number) {
    if (missingNotes.has(id)) return true
    return knownNoteIds != null && !knownNoteIds.has(id)
  }
  function persistRecent(ids: number[]) {
    recentNotes = ids
    sessionStorage.setItem('questsRecentNotes', JSON.stringify({ scope: navigationScope(), ids }))
  }
  function visitRecentNote(id: number) {
    if (isMissing(id)) return
    let saved: { scope?: string; ids?: number[] } = {}
    try {
      saved = JSON.parse(sessionStorage.getItem('questsRecentNotes') ?? '{}')
    } catch {
      /* ignore invalid session */
    }
    const ids =
      saved.scope === navigationScope() && Array.isArray(saved.ids)
        ? saved.ids.filter((id) => Number.isInteger(id) && id > 0)
        : []
    persistRecent([id, ...ids.filter((previous) => previous !== id)].slice(0, 10))
  }
  function dropFromRecent(id: number) {
    if (!recentNotes.includes(id)) return
    persistRecent(recentNotes.filter((previous) => previous !== id))
  }
  /** Take one chip off the visit strip. The open note yields to a neighbour. */
  function dismissRecentNote(id: number) {
    const index = recentNotes.indexOf(id)
    if (index < 0) return
    const rest = recentNotes.filter((previous) => previous !== id)
    persistRecent(rest)
    if (selectedNoteId !== id) return
    const next = rest[Math.min(index, rest.length - 1)]
    if (next != null) selectNote(next)
  }
  /** The note cannot be opened. It leaves the visit strip; leaving the page also drops the address entry. */
  function noteMissing(id: number) {
    missingNotes.add(id)
    confirmedNotes.delete(id)
    knownNoteIds?.delete(id)
    dropFromRecent(id)
    if (recentCenters.some((c) => c.kind === 'note' && c.id === id))
      persistCenters(recentCenters.filter((c) => !(c.kind === 'note' && c.id === id)))
    if (selectedNoteId === id) {
      danglingMissing = true
      if (noteHistory[noteHistoryIndex] === id) {
        noteHistory = noteHistory.slice(0, noteHistoryIndex)
        noteEntries = noteEntries.slice(0, noteHistoryIndex)
        noteHistoryIndex = noteHistory.length - 1
      }
    }
  }
  function noteAvailable(id: number) {
    missingNotes.delete(id)
    confirmedNotes.add(id)
    knownNoteIds?.add(id)
    visitRecentNote(id)
  }
  /** Catalog ids. Anything in the visit strip that is not among them is dropped. */
  function setKnownNotes(ids: number[]) {
    knownNoteIds = new Set(ids)
    for (const id of confirmedNotes) knownNoteIds.add(id)
    for (const id of missingNotes) knownNoteIds.delete(id)
    const next = recentNotes.filter((id) => knownNoteIds!.has(id))
    if (next.length !== recentNotes.length) persistRecent(next)
    if (selectedNoteId != null && isMissing(selectedNoteId)) noteMissing(selectedNoteId)
  }
  function persistCenters(items: RecentCenter[]) {
    recentCenters = items
    sessionStorage.setItem('questsRecentCenters', JSON.stringify({ scope: navigationScope(), items }))
  }
  /** sessionStorage survives reloads; hydrate once per session and only for the current workspace. */
  function hydrateCenters() {
    if (centersHydrated) return
    centersHydrated = true
    let saved: { scope?: string; items?: RecentCenter[] } = {}
    try {
      saved = JSON.parse(sessionStorage.getItem('questsRecentCenters') ?? '{}')
    } catch {
      /* ignore invalid session */
    }
    if (saved.scope === navigationScope() && Array.isArray(saved.items))
      recentCenters = saved.items.filter(
        (c) => !!c && (c.kind === 'quest' || c.kind === 'note') && Number.isInteger(c.id) && c.id > 0
      )
  }
  function visitRecentCenter(kind: RecentCenter['kind'], id: number) {
    const n = validId(id)
    if (n == null || (kind === 'note' && isMissing(n))) return
    hydrateCenters()
    persistCenters([{ kind, id: n }, ...recentCenters.filter((c) => !(c.kind === kind && c.id === n))].slice(0, 8))
  }
  /** Catalog ids: centers whose quest/note is gone leave the MRU. null — срез частичный, не чистить. */
  function setKnownCenters(questIds: number[] | null, noteIds: number[] | null) {
    hydrateCenters()
    const quests = questIds == null ? null : new Set(questIds)
    const notes = noteIds == null ? null : new Set(noteIds)
    const next = recentCenters.filter((c) => {
      const known = c.kind === 'quest' ? quests : notes
      return known == null || known.has(c.id)
    })
    if (next.length !== recentCenters.length) persistCenters(next)
  }
  let entry = 0
  function routeState() {
    return {
      ...history.state,
      questsEntry: entry,
      questsScope: navigationScope(),
      questsNotes: { ids: [...noteHistory], entries: [...noteEntries], index: noteHistoryIndex },
    }
  }
  function restoreNoteHistory() {
    if (history.state?.questsScope && history.state.questsScope !== navigationScope()) {
      recentNotes = []
      recentCenters = []
      noteHistory = []
      noteEntries = []
      noteHistoryIndex = -1
      entry = 0
      danglingMissing = false
      knownNoteIds = null
      missingNotes.clear()
      confirmedNotes.clear()
      const qs = new URLSearchParams(searchAfterWorkspaceSwitch(location.search))
      history.replaceState(routeState(), '', `${location.pathname}${qs.size ? `?${qs}` : ''}`)
      return
    }
    entry = Number.isInteger(history.state?.questsEntry) ? history.state.questsEntry : 0
    const saved = history.state?.questsNotes
    if (
      saved &&
      Array.isArray(saved.ids) &&
      Array.isArray(saved.entries) &&
      saved.ids.length === saved.entries.length &&
      saved.entries.every((n: unknown) => Number.isInteger(n) && Number(n) >= 0) &&
      saved.ids.every((id: unknown) => Number.isInteger(id) && Number(id) > 0) &&
      Number.isInteger(saved.index) &&
      saved.index >= 0 &&
      saved.index < saved.ids.length
    ) {
      // Older entries hold a prefix. Retain known forward visits and write them
      // back on pop so reloading while looking backwards preserves the trail.
      if (!saved.ids.every((id: number, i: number) => noteHistory[i] === id) || saved.ids.length > noteHistory.length) {
        noteHistory = saved.ids
        noteEntries = saved.entries
      }
      noteHistoryIndex = saved.index
    }
  }
  function replaceSearch(params: Record<string, unknown>) {
    const qs = new URLSearchParams()
    for (const [key, value] of Object.entries(params)) if (value != null && value !== '') qs.set(key, String(value))
    const url = `${location.pathname}${qs.size ? `?${qs}` : ''}`
    if (url !== location.pathname + location.search) {
      // Preserve the current note before leaving it for another view.
      history.replaceState(routeState(), '', location.href)
      entry++
      history.pushState(routeState(), '', url)
    }
  }
  function rememberNote(id: number, push: boolean) {
    const missing = isMissing(id)
    if (!missing) visitRecentNote(id)
    const pending = takePendingFragment(id)
    const hash = pending
      ? `#${pending}`
      : !push && validNoteHash(location.hash) && location.search === `?note=${id}`
        ? location.hash
        : ''
    const same = location.search === `?note=${id}` && location.hash === hash
    const url = `${location.pathname}?note=${id}${hash}`
    // The page being left was a note that never belonged in the trail: overwrite it.
    if (danglingMissing && !missing) {
      if (noteHistory[noteHistoryIndex] !== id) {
        noteHistory = [...noteHistory.slice(0, noteHistoryIndex + 1), id]
        noteEntries = [...noteEntries.slice(0, noteHistoryIndex + 1), entry]
        noteHistoryIndex = noteHistory.length - 1
      } else {
        noteEntries = [...noteEntries]
        noteEntries[noteHistoryIndex] = entry
      }
      danglingMissing = false
      history.replaceState(routeState(), '', url)
      return
    }
    if (missing) {
      if (push && !same) {
        history.replaceState(routeState(), '', location.href)
        entry++
        history.pushState(routeState(), '', url)
      } else history.replaceState(routeState(), '', url)
      danglingMissing = true
      return
    }
    danglingMissing = false
    if (push && !same) {
      history.replaceState(routeState(), '', location.href)
      entry++
    }
    if (noteHistory[noteHistoryIndex] !== id) {
      noteHistory = [...noteHistory.slice(0, noteHistoryIndex + 1), id]
      noteEntries = [...noteEntries.slice(0, noteHistoryIndex + 1), entry]
      noteHistoryIndex = noteHistory.length - 1
    } else if (push && !same) {
      noteEntries = [...noteEntries]
      noteEntries[noteHistoryIndex] = entry
    }
    const state = routeState()
    if (push && !same) history.pushState(state, '', url)
    else history.replaceState(state, '', url)
  }
  function onPopState() {
    restoreNoteHistory()
    const route = initialRoute()
    view = (route.view ?? 'journal') as View
    selectedId = route.questId ?? null
    pendingSelectId = route.questId ?? null
    selectedNoteId = route.noteId ?? null
    selectedAttachmentId = route.attachmentId ?? null
    graphRoot = route.graphRoot ?? { type: null, id: null }
    restoreNoteHistory()
    history.replaceState(routeState(), '', location.href)
    danglingMissing = selectedNoteId != null && isMissing(selectedNoteId)
    if (selectedNoteId != null && !danglingMissing) visitRecentNote(selectedNoteId)
    if (selectedNoteId != null) deps.revealDetail('notes')
  }
  function goNoteHistory(index: number) {
    if (index >= 0 && index < noteHistory.length) history.go(noteEntries[index] - entry)
  }
  let selectedId = $state<number | null>(null)
  let selectedNoteId = $state<number | null>(null)
  let selectedAttachmentId = $state<number | null>(null)
  let graphVisit = $state(0)
  let graphRoot = $state<GraphRoot>({ type: null, id: null })
  /** Квест, который надо выбрать, когда список дозагрузится. */
  let pendingSelectId = $state<number | null>(null)

  const searchFor = (next: string) =>
    searchForRoute(next, {
      quest: selectedId,
      note: selectedNoteId,
      attachment: selectedAttachmentId,
      graph: graphRoot,
    })

  function slideTo(next: View) {
    const from = TAB_ORDER.indexOf(view)
    const to = TAB_ORDER.indexOf(next)
    if (from !== -1 && to !== -1 && from !== to) navDir = to > from ? 1 : -1
  }

  /** Стартовое состояние из адресной строки. */
  function start() {
    restoreNoteHistory()
    const route = initialRoute()
    if (route.noteId != null) rememberNote(route.noteId, false)
    if (route.view) view = route.view as View
    if (route.attachmentId != null) selectedAttachmentId = route.attachmentId
    if (route.noteId != null) selectedNoteId = route.noteId
    if (route.graphRoot) graphRoot = route.graphRoot as GraphRoot
    if (route.questId != null) {
      pendingSelectId = route.questId
      selectedId = route.questId
    }
    if (route.eventId != null) {
      view = 'calendar'
      queueMicrotask(() => window.dispatchEvent(new CustomEvent('quests:open-event', { detail: route.eventId })))
    }
  }

  function setView(next: string) {
    slideTo(next as View)
    view = next as View
    replaceSearch(searchFor(next))
  }

  /** Свободный горизонтальный свайп листает соседнюю вкладку шапки. */
  function swipeTab(dir: number) {
    const i = TAB_ORDER.indexOf(view)
    const next = i === -1 ? null : TAB_ORDER[i + dir]
    if (next) setView(next)
  }

  /** Карта связей с центром на одной сущности. */
  function openGraph(type: GraphRoot['type'], id: number | string) {
    graphVisit++
    slideTo('graph')
    graphRoot = { type, id: Number(id) }
    replaceSearch({ tab: 'graph', gt: type, gid: Number(id) })
    view = 'graph'
  }

  /** (null, null) — карту очистили. */
  function onGraphCenter(type: GraphRoot['type'], id: number | string | null) {
    graphRoot = id == null ? { type: null, id: null } : { type, id: Number(id) }
    // Every real centre (toolbar, cards, restored layout) feeds the recent-centres MRU.
    if ((type === 'quest' || type === 'note') && id != null) visitRecentCenter(type, Number(id))
    replaceSearch(searchFor('graph'))
  }

  /** Календарь → История за один день. Адрес пишется первым: История читает фильтры при монтировании. */
  function openHistoryDay(dayKey: string) {
    slideTo('history')
    replaceSearch({ tab: 'history', day: dayKey })
    view = 'history'
  }

  /** A tab with something picked in it (runs filtered, a script, a hook): the address first, the page reads it when it shows. */
  function openTarget(t: OpenTarget) {
    if (t.kind === 'ref') return openRef(t.ref, t.id)
    const search = searchOfTarget(t)
    if (!search) return
    const next = String(search.tab) as View
    slideTo(next)
    replaceSearch(search)
    view = next
    window.dispatchEvent(new CustomEvent('quests:route', { detail: search }))
  }

  function selectQuest(id: number, { pushUrl = true } = {}) {
    const n = validId(id)
    if (n == null) return
    pendingSelectId = n
    selectedId = n
    if (view !== 'journal') {
      slideTo('journal')
      view = 'journal'
    }
    if (pushUrl) replaceSearch({ quest: n })
    deps.revealDetail('journal')
    try {
      window.focus()
    } catch {
      /* браузеры часто запрещают фокус из фона */
    }
  }

  function selectNote(id: number | null, { pushUrl = true } = {}) {
    const n = validId(id)
    if (n == null) {
      selectedNoteId = null
      if (pushUrl) replaceSearch({ tab: 'notes' })
      deps.revealList('notes')
      return
    }
    selectedNoteId = n
    if (view !== 'notes') {
      slideTo('notes')
      view = 'notes'
    }
    if (pushUrl) rememberNote(n, true)
    deps.revealDetail('notes')
  }

  function selectAttachment(id: number | null, { pushUrl = true } = {}) {
    const n = validId(id)
    if (n == null) {
      selectedAttachmentId = null
      if (pushUrl) replaceSearch(searchFor('attachments'))
      return
    }
    selectedAttachmentId = n
    if (view !== 'attachments') {
      slideTo('attachments')
      view = 'attachments'
    }
    if (pushUrl) replaceSearch({ attachment: n })
  }

  function clearQuest({ pushUrl = true } = {}) {
    selectedId = null
    pendingSelectId = null
    if (pushUrl) replaceSearch(searchFor(view))
    deps.revealList('journal')
  }

  /** Открыть сущность по ссылке вида kind=id (репозиторий — ещё и path внутри него). */
  function openRef(kind: string, id: number, path?: string) {
    if (kind === 'repo') {
      slideTo('repositories')
      replaceSearch(path ? { repo: id, path } : { repo: id })
      view = 'repositories'
      window.dispatchEvent(new CustomEvent('quests:repository', { detail: { id, path } }))
      return
    }
    if (kind === 'note') return selectNote(id)
    if (kind === 'attachment') return selectAttachment(id)
    if (kind === 'quest') return selectQuest(id)
    if (kind === 'questline') {
      const first = deps.quests().find((q) => q.questline_id === id)
      if (first) selectQuest(first.id)
      else setView('journal')
      return
    }
    if (kind === 'step') {
      const owner = deps.quests().find((q) => q.steps?.some((s) => s.id === id))
      if (owner) selectQuest(owner.id)
      return
    }
    if (kind === 'template') deps.openTemplate(id)
    if (kind === 'event') {
      slideTo('calendar')
      replaceSearch({ event: id })
      view = 'calendar'
      // After the calendar tab mounts and subscribes to quests:open-event.
      queueMicrotask(() => window.dispatchEvent(new CustomEvent('quests:open-event', { detail: id })))
    }
  }

  const api = {
    get view() {
      return view
    },
    set view(v: View) {
      view = v
    },
    get navDir() {
      return navDir
    },
    get selectedId() {
      return selectedId
    },
    set selectedId(v: number | null) {
      selectedId = v
    },
    get selectedNoteId() {
      return selectedNoteId
    },
    set selectedNoteId(v: number | null) {
      selectedNoteId = v
    },
    get selectedAttachmentId() {
      return selectedAttachmentId
    },
    set selectedAttachmentId(v: number | null) {
      selectedAttachmentId = v
    },
    get graphVisit() {
      return graphVisit
    },
    get graphRoot() {
      return graphRoot
    },
    get pendingSelectId() {
      return pendingSelectId
    },
    set pendingSelectId(v: number | null) {
      pendingSelectId = v
    },
    get recentNotes() {
      return recentNotes
    },
    get recentCenters() {
      hydrateCenters()
      return recentCenters
    },
    visitRecentCenter,
    setKnownCenters,
    get noteHistory() {
      return noteHistory
    },
    get noteHistoryIndex() {
      return noteHistoryIndex
    },
    goNoteHistory,
    dismissRecentNote,
    onPopState,
    searchFor,
    start,
    setView,
    swipeTab,
    openGraph,
    onGraphCenter,
    openHistoryDay,
    openTarget,
    selectQuest,
    selectNote,
    noteMissing,
    noteAvailable,
    setKnownNotes,
    selectAttachment,
    clearQuest,
    openRef,
  }
  return api
}
