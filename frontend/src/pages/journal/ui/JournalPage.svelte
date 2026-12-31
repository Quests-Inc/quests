<script lang="ts">
  import { createEntitySearch } from '@/shared/lib/entitySearch.svelte.ts'
  import { questCatalog, questHold, questWatch, REST_QUEST_SLICES, ensureQuestIds, groupQuestsByCategory, inScope, listOpenOrAll, questSpec, scopeQuestlineChoices, type CategoryScope } from '@/entities/quest'
  import { noteCatalog } from '@/entities/note'
  import { QuestDetail } from '@/widgets/quest-detail'
  import { QuestSidebar } from '@/widgets/quest-sidebar'
  import SidebarLayout from '@/shared/ui/SidebarLayout.svelte'
  import { parseQuery, passes, setToken, tokenValues } from '@/shared/lib/searchFlags.ts'

  let {
    loading,
    categories = [],
    questlines = [],
    selectedId = null,
    selected = null,
    nowMs,
    labels = {},
    kbStepId = null,
    statusBusy = false,
    deleting = false,
    stepBusyId = null,
    stepEditId = null,
    stepEditValue = '',
    onSelect,
    pickedIds = new Set<number>(),
    onRowClick,
    onClearPicked,
    onSelectAll,
    onTogglePin,
    onQuestContextMenu,
    onLineContextMenu,
    onStepContextMenu,
    onOpenGraph,
    onToggleCompleted,
    onOpenEdit,
    onRequestDelete,
    onBumpStep,
    onBeginEditStep,
    onStepEditKeydown,
    onStepEditBlur,
    onStepEditInput,
    consumeRemoteEdit,
    onRef,
    onCreate,
    onQuestlineChange,
  }: {
    loading: boolean
    categories?: { id: number; slug?: string; label: string; sort_order?: number; color?: string }[]
    questlines?: { id: number; title: string; category_id?: number | null; color?: string; icon?: string }[]
    selectedId?: number | null
    selected?: { id: number; questline_id?: number | null; steps?: unknown[] } | null
    nowMs: number
    labels?: Record<string, string>
    kbStepId?: number | null
    statusBusy?: boolean
    deleting?: boolean
    stepBusyId?: number | null
    stepEditId?: number | null
    stepEditValue?: string
    onSelect: (id: number) => void
    pickedIds?: ReadonlySet<number>
    onRowClick?: (event: MouseEvent, id: number, order: number[]) => boolean
    onClearPicked?: () => void
    onSelectAll?: (ids: number[]) => void
    onTogglePin: (quest: { id: number }, event: Event) => void
    onQuestContextMenu: (event: MouseEvent, quest: { id: number }) => void
    onLineContextMenu: (event: MouseEvent, line: { id: number }) => void
    onStepContextMenu: (event: MouseEvent, step: { id: number }) => void
    onOpenGraph: (type: string, id: number) => void
    onToggleCompleted: (quest?: { id: number }) => void
    onOpenEdit: (quest?: { id: number }) => void
    onRequestDelete: (quest?: { id: number }) => void
    onBumpStep: (step: { id: number }, delta: number, questId?: number | null) => void
    onBeginEditStep: (step: { id: number }, questId?: number | null) => void
    onStepEditKeydown: (event: KeyboardEvent, step: { id: number }) => void
    onStepEditBlur: (step: { id: number }) => void
    onStepEditInput: (value: string) => void
    consumeRemoteEdit: (questId: number | null) => boolean
    onRef?: (kind: string, id: number) => void
    onCreate?: () => void
    onQuestlineChange?: (line: { id: number }) => void
  } = $props()

  let quests = $derived(questCatalog.list)
  let notes = $derived(noteCatalog.list)
  let searchQuery = $state('')
  let categoryOpen = $state({} as Record<string, boolean>)
  let lineOpen = $state({} as Record<string, boolean>)
  let frozenOpen = $state(false)

  let questQuerySpec = $derived(questSpec({ categories }))
  let parsedQuestSearch = $derived(parseQuery(searchQuery, questQuerySpec))
  let autoTokens = $derived(tokenValues(parsedQuestSearch, 'auto'))
  let activeAuto = $derived<'running' | 'failed' | null>(
    autoTokens.includes('running') ? 'running' : autoTokens.includes('failed') ? 'failed' : null,
  )
  let showAllQuests = $derived(tokenValues(parsedQuestSearch, 'status').includes('all'))
  let scopeCategoryId = $derived.by(() => {
    const slug = tokenValues(parsedQuestSearch, 'cat')[0]
    if (slug === 'none') return 'none' as const
    return slug ? (categories.find((c) => c.slug === slug)?.id ?? null) : null
  })
  let scopeQuestlineId = $derived.by(() => {
    const v = tokenValues(parsedQuestSearch, 'line')[0]
    if (!v) return null
    const byId = questlines.find((l) => String(l.id) === v)
    if (byId) return byId.id
    return questlines.find((l) => (l.title || '').replace(/\s+/g, '_').toLowerCase() === v.toLowerCase())?.id ?? null
  })
  const scopeQuestlinesFor = (cat: CategoryScope) => scopeQuestlineChoices({ scopeCategoryId: cat, questlines, quests, showAll: showAllQuests })
  const remoteSearch = createEntitySearch(
    () => (parsedQuestSearch.text ? { q: parsedQuestSearch.text, types: ['quest', 'step'] } : null),
    { all: true },
  )
  let matchedQuests = $derived.by(() => {
    const local = quests.filter((q) => passes(parsedQuestSearch, questQuerySpec, q))
    if (remoteSearch.hits == null) return local
    const ids = new Set(remoteSearch.hits.map((h) => (h.kind === 'step' ? h.parent_id : h.kind === 'quest' ? h.id : null)))
    return local.filter((q) => ids.has(q.id))
  })
  let parsedWithoutAuto = $derived(
    autoTokens.length > 0 ? parseQuery(setToken(searchQuery, 'auto', []), questQuerySpec) : parsedQuestSearch,
  )
  let baseMatchedForAuto = $derived.by(() => {
    const local = quests.filter((q) => passes(parsedWithoutAuto, questQuerySpec, q))
    if (remoteSearch.hits == null) return local
    const ids = new Set(remoteSearch.hits.map((h) => (h.kind === 'step' ? h.parent_id : h.kind === 'quest' ? h.id : null)))
    return local.filter((q) => ids.has(q.id))
  })
  let autoProgressQuests = $derived(
    inScope(
      baseMatchedForAuto.filter((q) => Boolean((q as any).in_auto_progress)),
      { categoryId: scopeCategoryId, questlineId: scopeQuestlineId },
    ),
  )
  let failedInboxQuests = $derived(
    inScope(
      baseMatchedForAuto.filter((q) => q.status === 'failed' && q.failure_inbox),
      { categoryId: scopeCategoryId, questlineId: scopeQuestlineId },
    ),
  )
  let listedQuests = $derived.by(() => {
    if (autoTokens.length > 0) return matchedQuests
    const statusTokens = tokenValues(parsedQuestSearch, 'status')
    let list = listOpenOrAll(matchedQuests, { showAll: showAllQuests, statusTokens })
    if (!showAllQuests && statusTokens.length === 0) {
      list = list.filter((q) => !(q as any).in_auto_progress || q.id === selectedId)
    }
    if (showAllQuests || statusTokens.length > 0 || selectedId == null || list.some((q) => q.id === selectedId)) return list
    const current = matchedQuests.find((q) => q.id === selectedId)
    return current ? [...list, current] : list
  })
  let scopedQuests = $derived(inScope(listedQuests, { categoryId: scopeCategoryId, questlineId: scopeQuestlineId }))
  let byCategory = $derived(groupQuestsByCategory(scopedQuests, categories, questlines))
  let frozenQuests = $derived(inScope(matchedQuests.filter((q) => q.status === 'frozen'), { categoryId: scopeCategoryId, questlineId: scopeQuestlineId }))
  let frozenCount = $derived(
    questHold.frozenLoaded ? frozenQuests.length : Math.max(frozenQuests.length, questHold.frozenCount),
  )
  const STATUS_NAME: Record<string, string> = { done: 'completed', overdue: 'expired' }

  $effect(() => {
    const tokens = tokenValues(parsedQuestSearch, 'status')
    const showClosed = showAllQuests || tokens.includes('all')
    const slices = showClosed ? [...REST_QUEST_SLICES] : []
    if (!showClosed) {
      for (const token of tokens) {
        const status = STATUS_NAME[token] ?? token
        if (status === 'active' || status === 'expired' || status === 'all') continue
        slices.push({ key: status, status })
      }
    }
    const scoped = scopeCategoryId != null || scopeQuestlineId != null
    if ((frozenOpen || scoped) && !slices.some((slice) => slice.key === 'frozen')) {
      slices.push({ key: 'frozen', status: 'frozen' })
    }
    questWatch('journal', slices)
  })
  $effect(() => {
    if (selectedId == null || selected) return
    void ensureQuestIds([selectedId]).catch(() => {})
  })

  $effect(() => {
    const hits = remoteSearch.hits
    if (!hits) return
    const ids = new Set<number>()
    for (const hit of hits) {
      const id = hit.kind === 'step' ? hit.parent_id : hit.kind === 'quest' ? hit.id : null
      if (id) ids.add(id)
    }
    const missing = [...ids].filter((id) => !quests.some((q) => q.id === id))
    if (missing.length) void ensureQuestIds(missing)
  })

  function setShowAll(on: boolean) {
    const rest = tokenValues(parsedQuestSearch, 'status').filter((v) => v !== 'all')
    searchQuery = setToken(searchQuery, 'status', on ? [...rest, 'all'] : rest)
  }
  function setScopeCategory(id: CategoryScope) {
    const slug = id == null ? null : id === 'none' ? 'none' : categories.find((c) => c.id === id)?.slug
    searchQuery = setToken(setToken(searchQuery, 'line', []), 'cat', slug ? [slug] : [])
  }
  function setScopeQuestline(id: number | null) {
    searchQuery = setToken(searchQuery, 'line', id == null ? [] : [String(id)])
  }
  function toggleAutoFilter(kind: 'running' | 'failed') {
    searchQuery = setToken(searchQuery, 'auto', activeAuto === kind ? [] : [kind])
  }
  function isCategoryOpen(key: string | number) {
    return categoryOpen[key] !== false
  }
  function toggleCategory(key: string) {
    categoryOpen = { ...categoryOpen, [key]: !isCategoryOpen(key) }
  }
  function isLineOpen(catKey: string, lineKey: string) {
    const id = `${catKey}:${lineKey}`
    return lineOpen[id] !== false
  }
  function toggleLine(catKey: string, lineKey: string) {
    const id = `${catKey}:${lineKey}`
    lineOpen = { ...lineOpen, [id]: !isLineOpen(catKey, lineKey) }
  }
</script>

<SidebarLayout key="journal" hasSelection={selectedId != null} class="journal__body">
  {#snippet sidebar()}
  <QuestSidebar
    searchPending={remoteSearch.pending}
    searchError={remoteSearch.error}
    {loading}
    {quests}
    {matchedQuests}
    {listedQuests}
    {byCategory}
    {frozenQuests}
    {frozenCount}
    {frozenOpen}
    onToggleFrozen={() => (frozenOpen = !frozenOpen)}
    autoProgressCount={autoProgressQuests.length}
    failedInboxCount={failedInboxQuests.length}
    autoFilter={activeAuto}
    onToggleAutoFilter={toggleAutoFilter}
    {categories}
    {scopeCategoryId}
    {scopeQuestlineId}
    {scopeQuestlinesFor}
    onScopeCategory={setScopeCategory}
    onScopeQuestline={setScopeQuestline}
    bind:searchQuery
    {showAllQuests}
    onShowAll={setShowAll}
    querySpec={questQuerySpec}
    parsedSearch={parsedQuestSearch}
    {selectedId}
    {categoryOpen}
    {lineOpen}
    {nowMs}
    {onSelect}
    {pickedIds}
    {onRowClick}
    {onClearPicked}
    {onSelectAll}
    {onTogglePin}
    {onQuestContextMenu}
    {onLineContextMenu}
    onToggleCategory={toggleCategory}
    onToggleLine={toggleLine}
    {labels}
    {onRef}
    {onCreate}
  />
  {/snippet}
  <QuestDetail
    {onOpenGraph}
    {selected}
    {kbStepId}
    {quests}
    {showAllQuests}
    {nowMs}
    {statusBusy}
    {deleting}
    {consumeRemoteEdit}
    {stepBusyId}
    {stepEditId}
    {stepEditValue}
    {onToggleCompleted}
    {onOpenEdit}
    {onRequestDelete}
    {onBumpStep}
    {onBeginEditStep}
    {onStepEditKeydown}
    {onStepEditBlur}
    {onStepEditInput}
    onQuestTitleContextMenu={onQuestContextMenu}
    onLineHeadContextMenu={(e) => {
      const line = questlines.find((l) => l.id === selected?.questline_id)
      if (line) onLineContextMenu(e, line)
    }}
    {onStepContextMenu}
    onSelectQuest={onSelect}
    {onCreate}
    {labels}
    {onRef}
    {notes}
    {questlines}
    {onQuestlineChange}
  />
</SidebarLayout>
