<script lang="ts">
 import {attachmentImage,showImages} from '@/shared/lib/imageViewer.svelte.ts'
 import {isRaster} from '@/entities/attachment'
  import { uploadUnboundAttachment } from '@/shared/api/attachments.ts'
  import { onDestroy } from 'svelte'
  import { createEntitySearch, searchFilters, searchTypes } from '@/shared/lib/entitySearch.svelte.ts'
  import { parseQuery } from '@/shared/lib/searchFlags.ts'

  import { computeTiers, LAYOUTS } from '@/entities/graph'
  import { noteCatalog } from '@/entities/note'
  import { ENTITY_SPEC, questCatalog } from '@/entities/quest'
  import { DraftEntityModal, QuestModal, StepModal } from '@/features/quest-edit'
  import { FindEntityModal } from '@/features/find-entity'
  import { putGraphDraftRoots } from '@/shared/api/graph.ts'
  import { copyText } from '@/shared/lib/clipboard.ts'
  import { clearGraphPresence, setGraphPresence } from '@/shared/lib/graphPresence.svelte.ts'
  import { clearRevealedNotes } from '@/shared/lib/privateReveal.svelte.ts'
  import { toast } from '@/shared/lib/toasts.svelte.ts'
  import ConfirmModal from '@/shared/ui/ConfirmModal.svelte'
  import ContextMenu from '@/shared/ui/ContextMenu.svelte'
  import { GraphDraftLog, createGraphDraft, createGraphEdits } from '@/features/graph-draft'
  import { GraphCanvas, createCardResize, createClusterFolds, createGraphGestures, createGraphStage, createLinkMode } from '@/widgets/graph-canvas'
  import { createArrowNavigation } from '../model/arrowNavigation.ts'
  import { handleGraphKey } from '../model/keys.ts'
  import { createGraphMenu } from '../model/menu.svelte.ts'
  import { createGraphPrefs } from '../model/prefs.svelte.ts'
  import { createGraphQuery } from '../model/query.svelte.ts'
  import GraphToolbar from './GraphToolbar.svelte'
  import GraphLayouts from './GraphLayouts.svelte'
  import { createGraphLayouts } from '../model/layouts.svelte.ts'
  import SidebarLayout from '@/shared/ui/SidebarLayout.svelte'

  /**
   * Relations map tab: what a quest/note is connected to, drawn from existing
   * ownership, step order and reference tokens. Nodes are HTML cards (so
   * markdown renders and long text scrolls); the SVG layer only draws edges.
   * Состояние разнесено по контроллерам model/: загрузка, поле, жесты, черновик, меню.
   */
  let {
    active = true,
    rootType = null,
    rootId = null,
    nonce = 0,
    rootNonce = 0,
    questlines = [],
    labels = {},
    onCenter,
    onOpen,
    centerHistory = [],
  }: {
    active?: boolean
    rootType?: 'quest' | 'note' | 'questline' | 'event' | 'attachment' | null
    rootId?: number | null
    nonce?: number
    rootNonce?: number
    questlines?: { id: number; title?: string }[]
    labels?: Record<string, string>
    onCenter?: (type: string | null, id: number | null) => void
    onOpen?: (kind: string, id: number) => void
    /** MRU of map centres, recorded by the navigation; resolved against the catalogs for empty-state cards. */
    centerHistory?: { kind: 'quest' | 'note'; id: number }[]
  } = $props()

  let quests = $derived(questCatalog.list)
  let notes = $derived(noteCatalog.list)

  const prefs = createGraphPrefs(null)
  let zoneDrawing = $state(false)
  let panMode = $state(false)
  const saved = new Map<string, { x: number; y: number }>()
  // Поле, черновик и жесты читают друг друга только после сборки. Методы до этого не зовутся.
  let stage: ReturnType<typeof createGraphStage>
  let query: ReturnType<typeof createGraphQuery>
  let gest: ReturnType<typeof createGraphGestures>
  let gd: ReturnType<typeof createGraphDraft>
  let lk: ReturnType<typeof createLinkMode>
  let edits: ReturnType<typeof createGraphEdits>

  const folds = createClusterFolds({
    saved,
    getNodes: () => stage.nodes,
    getGroups: () => stage.groups,
  })
  gd = createGraphDraft({
    getCenter: () => query.center,
    setCenter: (c) => query.setCenter(c),
    getNodes: () => stage.nodes,
    getSaved: () => saved,
    resetPositions: () => folds.forgetPositions(),
  })
  gest = createGraphGestures({
    onInteract: () => stage.interact(),
    minZoom: () => stage.minimumZoom,
    getStage: () => stage.el,
    nodes: () => stage.nodes,
    nodeMap: () => stage.nodeMap,
    touchView: () => stage.touch(),
    isLinking: () => !!lk.linking,
    finishLink: (n) => lk.finish(n),
    setLinkCursor: (p) => {
      lk.cursor = p
    },
    selectMode: () => stage.selectMode,
    panMode: () => panMode,
    enterSelect: () => stage.enterSelect(),
    getPicked: () => stage.picked,
    setPicked: (s) => stage.setPicked(s),
    getSaved: () => saved,
    select: (n) => {
      stage.select(n)
      if(n.type==='attachment'&&isRaster({content_type_detected:n.mime})){
        const images=stage.nodes.filter(node=>node.type==='attachment'&&isRaster({content_type_detected:node.mime})).map(node=>attachmentImage({id:node.id,filename:node.title}))
        showImages(images,attachmentImage({id:n.id,filename:n.title}).src)
      }
    },
  })
  lk = createLinkMode({
    getNodeMap: () => stage.nodeMap,
    getEdges: () => stage.edges,
    addOp: (kind, payload) => gd.addOp(kind, payload),
    askDrop: (op) => gd.askDrop(op),
  })
  const parsedRootSearch = $derived(parseQuery(query?.rootQuery ?? '',ENTITY_SPEC))
  const rootSearch = createEntitySearch(() => query?.rootQuery.trim() ? {q:parsedRootSearch.text,types:searchTypes(parsedRootSearch,['quest','note','questline']),filters:searchFilters(parsedRootSearch,ENTITY_SPEC).filter(f=>f.key!=='type'),limit:12} : null)
  query = createGraphQuery({
    searchResults: () => ({parsed:parsedRootSearch,items:(rootSearch.hits ?? []).map(h=>({type:h.kind,id:h.id,title:h.title})),pending:rootSearch.pending,error:rootSearch.error}),
    prepareAddition: (type, id) => {
      const key = `${type}:${id}`
      // Preserve the current scene and put a newly requested root where it is visible.
      for (const n of stage.nodes) saved.set(n.key, { x: n.x, y: n.y })
      if (!saved.has(key)) {
        const cam = gest.cam, size = stage.stageSize
        saved.set(key, { x: (size.w / 2 - cam.x) / cam.k, y: (size.h / 2 - cam.y) / cam.k })
      }
      const hidden = new Set(prefs.hidden)
      hidden.delete(key)
      prefs.saveHidden(hidden)
      stage.focusNode(key)
    },
    getTreeSettings: (key) => prefs.trees[key],
    initTree: (key, depth) => { if (!prefs.trees[key]) prefs.setTree(key, { depth, layout: stage.layoutMode }) },
    getActive: () => active,
    getRootType: () => rootType ?? null,
    getRootId: () => rootId ?? null,
    getNonce: () => nonce,
    getRootNonce: () => rootNonce,
    getExpandKeys: () => prefs.expandKeys,
    getReloadTick: () => gd.reloadTick,
    getDraftRoots: () => gd.draft.roots,
    getHiddenSize: () => prefs.hidden.size,
    getQuests: () => quests,
    getNotes: () => notes,
    getQuestlines: () => questlines,
    onCenter: (type, id) => onCenter?.(type, id),
    onRetarget: async () => {
      await layouts.newTemporary()
      stage.selectedKey = null
      stage.clearLit?.()
    },
    prepareFresh: () => {
      stage.selectedKey = null
      folds.forgetPositions()
      prefs.setExpand([])
    },
    forgetPositions: () => folds.forgetPositions(),
    resetFolds: () => folds.reset(),
    setExpand: (keys) => prefs.setExpand(keys),
    saveHidden: (hidden) => prefs.saveHidden(hidden),
    cancelLink: () => lk.cancel(),
    clearEditing: () => {
      edits.editing = null
    },
    clearSelection: () => {
      stage.selectedKey = null
    },
    loadDraft: () => gd.load(),
  })
  stage = createGraphStage({
    getAutoFocus: () => !layouts.busy,
    getTrees: () => Object.entries(query.memberships).map(([key, keys]) => ({ key, keys, layout: prefs.trees[key]?.layout ?? stage.layoutMode })),
    getActive: () => active,
    getData: () => query.data,
    getDraft: () => gd.draft,
    getDepth: () => query.depth,
    getQuests: () => quests,
    prefs,
    saved,
    folds,
    initialLayout: prefs.layoutMode,
    getCam: () => gest.cam,
    setCam: (cam) => {
      gest.cam = cam
    },
    clearMarquee: () => {
      gest.marquee = null
    },
    loadDraft: () => gd.load(),
  })
  edits = createGraphEdits({
    ops: () => gd.draft.ops,
    addOp: (kind, payload) => gd.addOp(kind, payload),
    reloadDraft: () => gd.load(),
    edges: () => stage.edges,
    noteTitles: () => [...notes.map((x) => x.title), ...stage.nodes.filter((x) => x.type === 'note').map((x) => x.title)],
  })

  async function hideKeys(keys: string[]) {
    if (await stage.hideKeys(keys)) await query.clearMap()
  }
  async function hidePicked() {
    if (await stage.hidePicked()) await query.clearMap()
  }
  function showChanges(key: string) {
    if (stage.showChanges(key)) gd.open = true
  }

  const resize = createCardResize({
    getK: () => gest.cam.k,
    touchView: () => stage.touch(),
    getSaved: () => saved,
    setSize: (key, size) => prefs.setSize(key, size),
    remeasure: () => stage.compose(),
  })

  const menu = createGraphMenu({
    worldAt: (e) => gest.worldAt(e),
    isLinking: () => !!lk.linking,
    cancelLink: () => lk.cancel(),
    selectMode: () => stage.selectMode,
    pickedHas: (key) => stage.picked.has(key),
    pickedSize: () => stage.picked.size,
    setSelectedKey: (key) => {
      stage.selectedKey = key
    },
    select: (n) => stage.select(n),
    collapseKey: (g) => stage.collapseKey(g),
    getDraftRoots: () => gd.draft.roots,
    getRootKey: () => query.data?.root,
    getNodes: () => stage.nodes,
    getExpandKeys: () => prefs.expandKeys,
    openTarget: (n) => stage.openTarget(n),
    ownExpand: (key) => prefs.ownExpand(key),
    outgoingRefs: (n) => stage.outgoingRefs(n),
    childKeys: (n, type) => stage.childKeys(n, type),
    parentNote: (n) => stage.parentNote(n),
    titleOf: (key) => stage.titleOf(key),
    hidePicked,
    toggleSelectMode: () => stage.toggleSelectMode(),
    copyRef: (n) =>
      void copyText(`${n.type}=${n.id}`).then(() => toast(`Скопировано ${n.type}=${n.id}`, { kind: 'success', ttl: 1600 })),
    highlightEdge: (edge) => stage.highlight(edge),
    getLit: () => stage.lit,
    fit: () => stage.fit(),
    clearPicked: () => stage.clearPicked(),
    hideKeys,
    createNoteHere: (at, linkFrom) => edits.createNoteHere(at, linkFrom),
    openEntity: (kind, at, extra) => edits.openEntity(kind, at, extra),
    startEdit: (n, at) => edits.startEdit(n, at),
    addOp: (kind, payload) => gd.addOp(kind, payload),
    askDrop: (op) => gd.askDrop(op),
    startLink: (mode, n) => lk.start(mode, n),
    collapse: (key) => folds.collapse(key),
    disband: (owner) => folds.disband(owner),
    unlinkRef: (n, target) => lk.unlinkRef(n, target),
    setExpand: (keys) => prefs.setExpand(keys),
    loadDraft: () => gd.load(),
    putRoots: putGraphDraftRoots,
    onOpen,
    recenter: (n) => query.recenter(n),
    board: () => layouts.current,
    place: (id,key,at) => layouts.placePosition(id,key,at),
    saved,
  })

  const layouts = createGraphLayouts({
    hideScene: () => stage.hideScene(),
    revealScene: () => stage.revealScene(),
    beginScene: (state) => {
      query.beginScene()
      prefs.restoreZones(state.zones ?? [])
      stage.beginScene(state)
    },
    endScene: () => query.endScene(),
    center: () => query.center,
    setCenter: (c) => query.setCenter(c),
    clearCenter: async () => query.setCenter({ type: null, id: null }, false),
    roots: () => gd.draft.roots,
    writeRoots: putGraphDraftRoots,
    loadDraft: () => gd.load(),
    depth: { get: () => query.depth, set: (d) => (query.depth = d) },
    layout: {
      get: () => stage.layoutMode,
      set: (l) => {
        stage.layoutMode = l
        prefs.layoutMode = l
      },
    },
    prefs,
    folds,
    nodes: () => stage.nodes,
    entities: () => stage.entities,
    titleOf: (key) => {
      const [kind, id] = key.split(':')
      const catalog = kind === 'note' ? notes : kind === 'quest' ? quests : kind === 'questline' ? questlines : []
      return catalog.find((n) => n.id === Number(id))?.title || stage.titleOf(key)
    },
    saved,
    cam: { get: () => gest.cam, set: (c) => (gest.cam = c) },
    stageSize: () => stage.stageSize,
    settled: () => !query.loading && !query.paused && !stage.previewing && stage.ready && stage.stageSize.w > 0 && stage.stageSize.h > 0,
    applyLayout: () => stage.applyLayout(),
    addRoot: (type,id) => query.addToMap(type,id),
    focusNode: (key) => stage.focusNode(key),
  }, { rememberActive: true })

  $effect(() => { if (!new URL(location.href).searchParams.has('rasterbench')) layouts.track() })

  /** Empty-state cards: saved layouts and recent centres resolved against the catalogs. */
  let layoutCards = $derived(layouts.items.filter((i) => !i.temporary).map((i) => ({ id: i.id, title: i.title })))
  let centerCards = $derived.by(() => {
    const questById = new Map(quests.map((q) => [q.id, q]))
    const noteById = new Map(notes.map((n) => [n.id, n]))
    return (centerHistory ?? []).flatMap((c) => {
      const item = c.kind === 'quest' ? questById.get(c.id) : noteById.get(c.id)
      const title = item?.title?.trim()
      if (!title) return []
      const color = c.kind === 'quest'
        ? (questById.get(c.id) as { category_color?: string } | undefined)?.category_color ?? null
        : (noteById.get(c.id) as { color?: string } | undefined)?.color ?? null
      return [{ id: `${c.kind}:${c.id}`, title, color, meta: c.kind === 'quest' ? 'Квест' : 'Заметка' }]
    })
  })
  /** A quick card opens the entity as the map centre — the same path as the toolbar root search. */
  function openCenterCard(cardId: string | number) {
    const [kind, raw] = String(cardId).split(':')
    const id = Number(raw)
    if ((kind === 'quest' || kind === 'note') && Number.isInteger(id) && id > 0) void query.chooseRoot({ type: kind, id })
  }
  /**
   * Same camera glide as prepareAddition / placeEntity (`stage.focusNode`).
   * Folded attachments live under cluster:<owner> — expand that ball, then queue focus
   * until rebuild puts the real card back (focusKey survives the missing node).
   */
  function focusPresence(key: string) {
    if (!stage.nodeMap.has(key) && key.startsWith('attachment:')) {
      for (const e of query.data?.edges ?? []) {
        if (e.kind !== 'structure' || e.to !== key) continue
        const ck = `cluster:${e.from}`
        const ball = stage.nodeMap.get(ck)
        if (ball) {
          folds.expand(ball)
          break
        }
      }
    }
    stage.focusNode(key)
  }

  // Cheap “is this attachment on the current map?” for the player — keys from the keep-alive scene only.
  $effect(() => {
    const keys = new Set(stage.entities.map((e) => e.key))
    for (const n of stage.nodes) keys.add(n.key)
    setGraphPresence(keys, focusPresence)
  })
  onDestroy(() => {
    clearGraphPresence()
    clearRevealedNotes()
    layouts.dispose()
    stage.cancelCamera()
  })

  function toggleSelectMode() {
    stage.toggleSelectMode()
    menu.close()
  }

  let linking = $derived(lk.linking)
  let draft = $derived(gd.draft)
  let data = $derived(query.data)
  let center = $derived(query.center)
  let error = $derived(query.error)
  let loading = $derived(query.loading)
  let ownerless = $derived(stage.ownerless)
  let full = $derived(stage.full)
  let selectMode = $derived(stage.selectMode)
  let canClear = $derived(query.canClear || prefs.zones.length > 0)
  let filteredOut = $derived(stage.filteredOut)
  let expanded = $derived(folds.expanded)
  let loose = $derived(folds.loose)
  let prevTier = new Map<string, string>()
  let tier = $derived.by(() => {
    const camNow = gest.cam
    const next = computeTiers({
      nodes: stage.view?.nodes,
      cam: { k: camNow.k, x: camNow.x, y: camNow.y },
      stage: stage.stageSize,
      ready: stage.ready,
      editingKey: edits.editing?.key,
      prev: prevTier,
    })
    prevTier = next
    return next
  })
  let flashOp = $derived(stage.flashOp)
  let selected = $derived(stage.selected)
  let questStatuses = $derived(prefs.questStatuses)
  let statusLabel = $derived(prefs.statusLabel)
  let typesLabel = $derived(prefs.typesLabel)
  let shownTypes = $derived(prefs.shownTypes)
  let found = $derived(query.found)
  let matches = $derived(found.items)
  let rootParsed = $derived(found.parsed)
  let ctx = $derived(menu.ctx)
  function targetTrees() {
    const keys = menu.ctx.group ? stage.picked : new Set(menu.ctx.node ? [menu.ctx.node.key] : [])
    const trees = Object.entries(query.memberships)
    return [...new Set([...keys].map((key) => trees.find(([root]) => root === key)?.[0] ?? trees.find(([, members]) => members.includes(key))?.[0]).filter((key): key is string => !!key))]
  }
  let ctxItems = $derived.by(() => {
    const items = menu.items()
    const roots = targetTrees()
    if (roots.length) items.push({ id: 'tree-settings', label: `Настройки деревьев (${roots.length})`, icon: 'settings', children: [
      { id: 'tree-layout', label: 'Раскладка', icon: 'layers', children: Object.entries(LAYOUTS).map(([value, label]) => ({ id: `tree-layout:${value}`, label, checked: roots.every((key) => prefs.trees[key]?.layout === value) })) },
      { id: 'tree-depth', label: 'Глубина', icon: 'list', children: [1, 2, 3].map((value) => ({ id: `tree-depth:${value}`, label: String(value), checked: roots.every((key) => (prefs.trees[key]?.depth ?? 2) === value) })) },
    ] })
    return items
  })
  function selectContextAction(id: string) {
    if (!id.startsWith('tree-layout:') && !id.startsWith('tree-depth:')) { void onCtxSelect(id); return }
    const roots = targetTrees()
    const affected = new Set(roots.flatMap((key) => query.memberships[key] ?? []))
    // Pin every unaffected card; only an explicit layout action releases the chosen trees.
    for (const n of stage.nodes) {
      if (id.startsWith('tree-layout:') && affected.has(n.key)) saved.delete(n.key)
      else saved.set(n.key, { x: n.x, y: n.y })
    }
    for (const key of roots) {
      const old = prefs.trees[key] ?? { depth: 2, layout: stage.layoutMode }
      prefs.setTree(key, id.startsWith('tree-layout:') ? { ...old, layout: id.slice(12) } : { ...old, depth: Number(id.slice(11)) })
    }
    if (id.startsWith('tree-layout:')) stage.applyLayout()
    menu.close()
  }
  let questModal = $derived(menu.questModal)
  let findModal = $derived(menu.findOpen)

  const onCtx = menu.onCtx
  const onGroupCtx = menu.onGroupCtx
  const onEdgeCtx = menu.onEdgeCtx
  const onCtxSelect = menu.onCtxSelect
  const onFilesPicked = menu.onFilesPicked
  const edgeActions = menu.edgeActions
  const collapseAll = folds.collapseAll
  const titleOf = stage.titleOf
  const fit = stage.fit
  const relayout = stage.relayout
  const toggleFull = stage.toggleFull
  const onFullscreenChange = stage.onFullscreenChange
  const clearMap = async () => { await query.clearMap(); prefs.restoreZones([]) }
  const addToMap = query.addToMap
  const chooseRoot = query.chooseRoot
  const recenter = query.recenter
  const startEditNote = edits.startEditNote
  const finishEdit = edits.finishEdit
  const toggleStatus = prefs.toggleStatus
  const toggleType = prefs.toggleType
  const onChooseRoot = chooseRoot

  function onLayoutChange() {
    prefs.layoutMode = stage.layoutMode
  }

  async function onPaste(e: ClipboardEvent) {
    if (!active || layouts.busy || e.target instanceof Element && e.target.closest('input,textarea,[contenteditable="true"]')) return
    const origin = layouts.current
    const files = [...(e.clipboardData?.files ?? [])]
    if (!files.length) return
    e.preventDefault()
    const cam = gest.cam, size = stage.stageSize
    const at = { x: (size.w / 2 - cam.x) / cam.k, y: (size.h / 2 - cam.y) / cam.k }
    for (const [i, file] of files.entries()) try {
      const attachment = await uploadUnboundAttachment(file)
      await layouts.placeEntity(origin, { type: 'attachment', id: attachment.id, title: attachment.filename }, { x: at.x + i * 110, y: at.y })
    } catch (err) { toast(err instanceof Error ? err.message : String(err), { kind: 'error' }) }
  }

  const arrows = createArrowNavigation({
    allowed: () => active && !layouts.busy && !ctx.open && !linking,
    move: (dx, dy, selected) => {
      stage.interact()
      if (selected && !panMode) {
        const keys = stage.picked.size ? stage.picked : new Set(stage.selectedKey ? [stage.selectedKey] : [])
        const cam = gest.cam
        for (const n of stage.nodes) if (keys.has(n.key)) {
          n.x += dx / cam.k; n.y += dy / cam.k
          saved.set(n.key, { x: n.x, y: n.y })
        }
        stage.touch()
      } else gest.cam = { ...gest.cam, x: gest.cam.x - dx, y: gest.cam.y - dy }
    },
  })
  onDestroy(() => arrows.stop())
  function onKey(e: KeyboardEvent) {
    if (arrows.down(e)) return
    handleGraphKey(e, {
      active,
      linking: !!linking,
      selectMode,
      panMode,
      full,
      hasLit: stage.lit != null,
      clearLit: () => stage.clearLit(),
      menuOpen: ctx.open,
      ownerless: ownerless.size,
      canClear,
      cancelLink: () => lk.cancel(),
      toggleSelect: () => toggleSelectMode(),
      togglePan: () => (panMode = !panMode),
      toggleFull: () => toggleFull(),
      save: () => gd.save(),
      undo: () => {
        const last = draft.ops[draft.ops.length - 1]
        if (last) void gd.askDrop(last)
      },
      fit: () => fit(),
      zoom: (dir) => gest.zoomStep(dir),
      selectAll: () => stage.selectAll(),
      remove: () => {
        if (selectMode && stage.picked.size) void hidePicked()
      },
      relayout: () => relayout(),
      clear: () => void clearMap(),
    })
  }

  $effect(() => {
    void query.syncRoot()
  })
  $effect(() => {
    if (active) void gd.load()
  })
  $effect(() => {
    void query.load()
  })
  $effect(() => {
    stage.leaveIfHidden(active)
    if (!active) arrows.stop()
  })
  $effect(() => {
    stage.poke()
  })
  $effect(() => {
    stage.compose()
  })
  $effect(() => {
    const node = stage.el
    if (!node) return
    return stage.watchSize(node)
  })
</script>

<svelte:window
  onpaste={onPaste}
  onkeydown={onKey}
  onkeyup={arrows.up}
  onblur={arrows.stop}
/>
<svelte:document onfullscreenchange={onFullscreenChange} />

<SidebarLayout key="graph" class="graph-shell">
  {#snippet sidebar()}
    <GraphLayouts {layouts} />
  {/snippet}
<div class="graph">
  <GraphToolbar
    bind:rootQuery={query.rootQuery}
    bind:pickOpen={query.pickOpen}
    bind:layoutMode={stage.layoutMode}
    bind:depth={query.depth}
    bind:showEdge={stage.showEdge}
    {matches}
    {rootParsed}
    {statusLabel}
    {filteredOut}
    {questStatuses}
    {typesLabel}
    {shownTypes}
    onChooseRoot={(m) => { query.rootQuery = ''; query.pickOpen = false; void addToMap(m.type, m.id) }}
    onToggleStatus={toggleStatus}
    onToggleType={toggleType}
    onLayoutChange={onLayoutChange}
  >
    <button type="button" class="graph__btn" class:graph__btn--on={zoneDrawing} aria-pressed={zoneDrawing} disabled={prefs.zones.length >= 200 && !zoneDrawing} title="Нарисовать область на карте (до 200 зон)" onclick={() => zoneDrawing = !zoneDrawing}>＋ Зона</button>
    {#if expanded.size || loose.size}
      <button type="button" class="graph__btn" onclick={collapseAll}>Свернуть вложения</button>
    {/if}
  </GraphToolbar>

  <GraphCanvas
    {active}
    textRevision={nonce}
    zones={prefs.zones}
    {zoneDrawing}
    onZonesChange={prefs.restoreZones}
    onZoneFinish={() => zoneDrawing = false}
    {stage}
    {gest}
    {folds}
    {lk}
    {resize}
    bind:editing={edits.editing}
    {data}
    {center}
    {error}
    {loading}
    switching={layouts.switching}
    {canClear}
    {tier}
    {edgeActions}
    {onCtx}
    {onGroupCtx}
    {onEdgeCtx}
    {onOpen}
    {labels}
    onStartEdit={(n, opts) => void startEditNote(n, false, opts?.caret ?? null)}
    onFinishEdit={finishEdit}
    onShowChanges={showChanges}
    onHidePicked={hidePicked}
    onToggleSelect={toggleSelectMode}
    {panMode}
    onTogglePan={() => (panMode = !panMode)}
    onClear={clearMap}
    onRecenter={() => selected && recenter(selected)}
    {layoutCards}
    {centerCards}
    onSelectLayout={(id) => void layouts.open(id)}
    onSelectCenter={openCenterCard}
  >
    {#if draft.ops.length}
      <GraphDraftLog
        ops={draft.ops}
        bind:open={gd.open}
        committing={gd.committing}
        ownerlessCount={ownerless.size}
        problems={gd.problems}
        {flashOp}
        {titleOf}
        onSave={gd.save}
        onCancelAll={() => (gd.cancelAsk = true)}
        onDrop={gd.askDrop}
      />
    {/if}
  </GraphCanvas>
</div>
</SidebarLayout>

<input bind:this={menu.fileInput} type="file" multiple hidden onchange={onFilesPicked} />

<QuestModal
  open={questModal.open}
  mode="create"
  defaults={{ description: questModal.desc, questline_id: questModal.questlineId }}
  {quests}
  {notes}
  attachments={[]}
  onClose={menu.closeQuest}
  onSaved={() => {}}
  onDraft={(payload) => gd.addOp('create_quest', { fields: payload, pos: questModal.at })}
/>

<DraftEntityModal
  open={edits.entityModal.open}
  kind={edits.entityModal.kind}
  initial={edits.entityModal.edit ? { title: edits.entityModal.edit.title, description: edits.entityModal.edit.description } : null}
  heading={edits.entityModal.edit?.heading ?? ''}
  {quests}
  {notes}
  onClose={edits.closeEntity}
  onSubmit={edits.submitEntity}
/>

<QuestModal
  open={edits.editQuest.open}
  mode="edit"
  quest={edits.editQuest.quest}
  {quests}
  {notes}
  attachments={[]}
  onClose={edits.closeEditQuest}
  onSaved={() => {}}
  onDraft={edits.draftEditQuest}
/>

<StepModal
  open={edits.editStep.open}
  questId={edits.editStep.questId}
  step={edits.editStep.step}
  {quests}
  {notes}
  questlines={[]}
  attachments={[]}
  onClose={edits.closeEditStep}
  onSaved={() => {}}
  onDraft={edits.draftEditStep}
/>

<!-- Quests follow the status filter; notes and questlines are offered as they are. -->
<FindEntityModal
  open={findModal}
  types={['quest', 'note', 'questline']}
  quests={quests.filter((q) => questStatuses.has(q.status))}
  {notes}
  {questlines}
  onClose={menu.closeFind}
  onPick={addToMap}
/>

<ConfirmModal
  open={gd.cancelAsk}
  title="Отменить все изменения?"
  message={`Черновик (${draft.ops.length}) будет сброшен, загруженные в него файлы удалены. В базе ничего не изменится.`}
  confirmLabel="Отменить всё"
  onCancel={() => (gd.cancelAsk = false)}
  onConfirm={gd.discard}
/>

<ConfirmModal
  open={gd.dropAsk != null}
  title="Убрать из черновика?"
  message={`Вместе с этим уберётся то, что на него опирается: всего операций ${gd.dropAsk?.ids.length ?? 0}.`}
  confirmLabel="Убрать"
  onCancel={() => (gd.dropAsk = null)}
  onConfirm={() => gd.dropAsk && gd.doDrop(gd.dropAsk.id)}
/>

<ContextMenu
  open={ctx.open}
  x={ctx.x}
  y={ctx.y}
  items={ctxItems}
  onSelect={selectContextAction}
  onClose={menu.close}
/>

<style>
  .graph {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    height: 100%;
    min-height: 0;
    padding: 0.75rem 1rem 1rem;
    box-sizing: border-box;
  }

  :global(.graph__btn) {
    padding: 0.25rem 0.7rem;
    border: 1px solid var(--color-border, #333);
    border-radius: 4px;
    background: transparent;
    color: var(--color-fg, #e8e8e8);
    font: inherit;
    font-size: var(--text-xs, 0.75rem);
    cursor: pointer;
  }

  :global(.graph__btn:hover) {
    border-color: var(--color-accent, #c9a227);
  }

  :global(.graph__btn--on) {
    border-color: #5aa9ff;
    color: #5aa9ff;
  }

  :global(.graph__btn--primary) {
    background: var(--color-accent, #c9a227);
    border-color: var(--color-accent, #c9a227);
    color: var(--color-bg, #121212);
    font-weight: 600;
  }

  :global(.graph__btn--primary:disabled) {
    opacity: 0.45;
    cursor: not-allowed;
  }

  /* Narrow (portrait) screens: the controls form an even grid and the page
     scrolls, so the map field can be tall instead of squeezed under them. */
  @media (max-width: 720px) {
    .graph {
      overflow-y: auto;
      overflow-x: hidden;
    }
  }
</style>
