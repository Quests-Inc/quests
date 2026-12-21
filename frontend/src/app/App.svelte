<script lang="ts">
  import { navigationScope } from '@/shared/lib/urlSearch.ts'
  import { refreshServerLimits } from '@/shared/api/capabilities.ts'
 import {listRepositories,resetRepositorySession} from '@/shared/api/repositories.ts'
 import {RepositoriesBlock} from '@/entities/repository'
 import ImageViewer from '@/shared/ui/ImageViewer.svelte'
  import { AudioPlayerHost } from '@/widgets/audio-player'
  // Quests web UI — orchestrator (state, load, overlays)
  import { CalendarPage } from '@/pages/calendar'
  import { HistoryPage } from '@/pages/history'
  import { JournalOverlays, JournalPage, createJournalDesk } from '@/pages/journal'
  import { RunnersPage } from '@/pages/runners'
  import { ScriptsPage } from '@/pages/scripts'
  import { HooksPage } from '@/pages/hooks'
  import { RunsPage } from '@/pages/runs'
  import { setOpenTarget } from '@/shared/lib/openTarget.ts'
  import { GraphPage } from '@/pages/graph'
  import { createNavigation } from '@/app/model/navigation.svelte.ts'
  import { TAB_ORDER, VIEW_TABS } from '@/shared/lib/viewTabs.ts'
  import { buildRefLabels } from '@/app/model/refLabels.ts'
  import { bindRefRegistries } from '@/app/model/refRegistry.svelte.ts'
  import {
    attachmentIdFromUrl,
    healthFrom,
    healthOffline,
    noteIdFromUrl,
    questIdFromUrl,
    replaceSearch,
    tabFromUrl,
  } from '@/app/model/route.ts'
  import { onMount, tick, untrack } from 'svelte'
  import { SLIDE_EASE, SLIDE_MS, slideTab } from '@/app/model/slideTab.ts'
  import { tabSwipe } from '@/shared/lib/tabSwipe.ts'
  import {
    listCategories, listQuestlines,
    listEvents,
    fetchHealth,
    fetchAuthState,
    logout as apiLogout,
    setUnauthorizedHandler,
  } from '@/shared/api/client.ts'
  import { subscribeQuestEvents } from '@/shared/lib/live.ts'
  import { ANY_HOST, touchValues } from '@/shared/lib/valueLive.svelte.ts'
  import { attachmentCatalog, attachmentHold, ensureAllAttachments, flattenAttachmentIndex, invalidateAttachmentLiveFlags, reloadAttachments, resetAttachmentCache } from '@/entities/attachment'
  import { invalidateNotes, noteCatalog, noteHold, reloadNotes, resetNoteCache } from '@/entities/note'
  import { NOTE_VIEWS, watchOpenContent } from '@/app/model/contentWatch.svelte.ts'
  import { questCatalog, refreshQuests, resetQuestCache } from '@/entities/quest'
  import { applyTheme, loadSavedTheme } from '@/shared/lib/theme.ts'
  import { installHotkeys, registerHotkeys } from '@/shared/lib/hotkeys.ts'
  import { foldRow, moveRow } from '@/shared/lib/listNav.ts'
  import { ActionAssistantModal } from '@/features/assistant'
  import { TemplatesHub } from '@/features/templates'
  import { SecretsModal } from '@/features/secrets'
  import { refreshTemplates, templateStore } from '@/entities/template'
  import { TagsModal } from '@/features/tags'
  import { loadWorkspaceList, SettingsModal, TrashSection } from '@/features/settings'
  import ToastHost from '@/shared/ui/ToastHost.svelte'
  import { JournalHeader } from '@/widgets/journal-header'
  import { sidebars, SIDEBAR_ONE_PANE } from '@/shared/lib/sidebar.svelte.ts'
  import { NotesPage } from '@/pages/notes'
  import { AttachmentsPage } from '@/pages/attachments'
  import { LoginScreen, InviteScreen, NoWorkspaceScreen } from '@/pages/auth'
  /** Auth gate: null = still checking, true/false = decided. */
  let authed = $state(null)
  /** Invitation link (?invite=…): shown instead of the journal until accepted. */
  let noWorkspace = $state(false)
  const inviteToken = new URLSearchParams(location.search).get('invite')
  /** Whether this instance uses accounts at all (false on an open local one). */
  let authRequired = $state(false)
  let username = $state('')
  /** Cleanup for the live subscription + timers, so logout can tear them down. */
  let stopApp: () => void = null
  let quests = $derived(questCatalog.list)
  let notes = $derived(noteCatalog.list)
  let attachmentIndex = $derived(attachmentCatalog.index)
  let loading = $state(true)
  let error = $state('')
  let liveStatus = $state('off')
  let health: { api: string, overlay: string, telegram: string, webdav: string, db?: string, detail?: Record<string, any> } = $state({
    api: 'unknown',
    overlay: 'unknown',
    telegram: 'unknown',
    webdav: 'unknown',
    db: 'unknown',
  })
  const nav = createNavigation({
    quests: () => quests,
    revealDetail: (tab) => revealDetailOnNarrow(tab),
    revealList: (tab) => revealListOnNarrow(tab),
    openTemplate: (id) => {
      templatesFocusId = id
      nav.setView('templates')
    },
  })
  const { setView, swipeTab, openGraph, onGraphCenter, openHistoryDay, clearQuest: clearSelectedQuest, openRef: onJournalRef } = nav
  function onTabSwipe(dir: 1 | -1) {
    if (dir === -1 && nav.view === 'journal') window.QuestsAndroid?.openSettings()
    else swipeTab(dir)
  }
  const selectQuestFromUi = nav.selectQuest
  const selectNoteFromUi = nav.selectNote
  const selectAttachmentFromUi = nav.selectAttachment
  const onGraphOpen = nav.openRef
  function isNarrowViewport() {
    try {
      return window.matchMedia(SIDEBAR_ONE_PANE).matches
    } catch {
      return false
    }
  }
  /** On a full-screen sidebar, picking an item should reveal it, not leave the list covering it. */
  function revealDetailOnNarrow(key: string) {
    if (isNarrowViewport()) sidebars.setCollapsed(key, true)
  }
  /** …and going back to the list should bring it back, not leave an empty detail pane. */
  function revealListOnNarrow(key: string) {
    if (isNarrowViewport()) sidebars.setCollapsed(key, false)
  }
  /** Bump to refresh the map after live events. */
  let graphNonce = $state(0)
  /** Bump to refresh the history feed after live events. */
  let historyNonce = $state(0)
  let categories = $state([])
  let questlines: { id: number, title: string, description?: string, category_id?: number | null, color?: string, icon?: string }[] = $state([])
  function onQuestlineChange(line: { id: number }) { questlines = questlines.map((item) => (item.id === line.id ? { ...item, ...line } : item)) }
  let calendarEvents: { id: number, title?: string, description?: string, color?: string, icon?: string, icon_url?: string | null, all_day?: boolean, starts_at?: string }[] = $state([])
  let secretsOpen = $state(false)
  /** entity the secrets modal opens on (context menu → «Секреты»), or null */
  let secretsOwner = $state((null as { kind: string, id: number } | null))
  /** template the templates modal opens for editing (a template=N link) */
  let templatesFocusId = $state((null as number | null))
  let templatesFocusEventId = $state((null as number | null))
  $effect(() => { const h = (e: Event) => { templatesFocusEventId = Number((e as CustomEvent).detail) || null; nav.setView('templates') }; window.addEventListener('quests:open-event-template', h); return () => window.removeEventListener('quests:open-event-template', h) })
  let tagsOpen = $state(false)
  let settingsOpen = $state(false)
  /** Section the settings modal scrolls to when opened (e.g. 'hotkeys'). */
  let settingsSection = $state((null as string | null))
  let assistantOpen = $state(false)
  let nowMs = $state(Date.now())
  let selected = $derived(quests.find((q) => q.id === nav.selectedId) ?? null)
  /** Every card, hidden included — only the Attachments tab shows hidden ones. */
  let allAttachments = $derived(flattenAttachmentIndex(attachmentIndex))
  let refLabels = $derived(buildRefLabels({ notes, quests, questlines, templates: templateStore.list, attachments: allAttachments, events: calendarEvents }))
  bindRefRegistries(() => ({ notes, quests, questlines, events: calendarEvents, labels: refLabels }))
  const rememberNotes = () => { if (noteHold.complete) nav.setKnownNotes(noteCatalog.list.map((n) => n.id)) }
  $effect(() => { if (noteHold.complete) nav.setKnownCenters(null, notes.map((n) => n.id)) }) // MRU cleanup once the full note catalog is loaded; quest slices are partial.
  async function load({ silent = false } = {}) {
    if (!silent) loading = true
    if (!silent) error = ''
    try {
      const prefer = nav.pendingSelectId ?? nav.selectedId ?? questIdFromUrl()
      const [, cats, lines, nextEvents] = await Promise.all([
        refreshQuests(prefer),
        listCategories(),
        listQuestlines(),
        listEvents().catch((): any[] => []),
        listRepositories().catch((): null => null),
        NOTE_VIEWS.has(nav.view) ? reloadNotes().then(rememberNotes) : Promise.resolve(),
        nav.view === 'attachments' ? ensureAllAttachments() : Promise.resolve(),
      ])
      const next = questCatalog.list
      categories = Array.isArray(cats) ? cats : []
      questlines = Array.isArray(lines) ? lines : []
      calendarEvents = Array.isArray(nextEvents) ? nextEvents : []
      if (prefer != null && next.some((q) => q.id === prefer)) {
        nav.selectedId = prefer
        nav.pendingSelectId = null
      } else if (prefer != null) {
        nav.pendingSelectId = null
        if (nav.selectedId === prefer) nav.selectedId = null
      }
      const preferNote = nav.selectedNoteId ?? noteIdFromUrl()
      if (preferNote != null) nav.selectedNoteId = preferNote
      if (noteHold.complete && nav.selectedNoteId != null && !notes.some((n) => n.id === nav.selectedNoteId)) {
        nav.selectedNoteId = null
      }
    } catch (e) {
      if (!silent) {
        error = e.message || String(e)
        resetQuestCache()
        resetNoteCache()
        resetAttachmentCache()
        resetRepositorySession()
        nav.selectedId = null
      }
    } finally {
      if (!silent) loading = false
    }
  }
  $effect(() => watchOpenContent(nav.view, rememberNotes))
  $effect(() => {
    if (!attachmentHold.ready) return
    const flat = flattenAttachmentIndex(attachmentCatalog.index)
    const prefer = nav.selectedAttachmentId ?? attachmentIdFromUrl()
    if (prefer != null && flat.some((a) => a.id === prefer)) nav.selectedAttachmentId = prefer
    else if (nav.selectedAttachmentId != null && !flat.some((a) => a.id === nav.selectedAttachmentId)) {
      nav.selectedAttachmentId = null
    }
  })
  function openTemplates() {
    nav.setView('templates')
  }
  function openSecrets(owner: { kind: string; id: number } | null = null) {
    secretsOwner = owner
    secretsOpen = true
  }
  function openTags() {
    tagsOpen = true
  }
  function openSettings(opts: { section?: string } | Event | null = null) {
    settingsSection = opts && !(opts instanceof Event) ? (opts.section ?? null) : null
    settingsOpen = true
  }
  const desk = createJournalDesk({
    getQuests: () => quests,
    getQuestlines: () => questlines,
    getSelected: () => selected,
    getSelectedId: () => nav.selectedId,
    setSelectedId: (id) => {
      nav.selectedId = id
    },
    selectQuest: (id, opts) => selectQuestFromUi(id, opts),
    reload: () => load({ silent: true }),
    setError: (message) => {
      error = message
    },
    getRefLabels: () => refLabels,
    openSecrets: (owner) => openSecrets(owner),
    openGraph: (type, id) => openGraph(type, id),
    openEvent: (id) => nav.openRef('event', id),
    onGraphDirty: () => {
      if (nav.view === 'graph') graphNonce += 1
    },
  })
  // Порядок вкладок задаёт направление слайда: см. model/navigation.svelte.ts
  let graphSeen = $state(false)
  let graphOn = $state(nav.view === 'graph')
  let graphEl = $state((null as HTMLDivElement | null))
  let prevView = nav.view
  // One duration for every tab: the map (kept mounted, animated by hand) and the others (`slideTab`) must feel the same.
  $effect(() => {
    const v = nav.view
    if (v === 'graph') graphSeen = true
    const was = prevView
    prevView = v
    if (v === was) return
    const dir = untrack(() => nav.navDir)
    if (v === 'graph') {
      graphOn = true
      void tick().then(() => {
        graphEl?.animate([{ transform: `translateX(${dir * 100}%)` }, { transform: 'none' }], { duration: SLIDE_MS, easing: SLIDE_EASE })
      })
    } else if (was === 'graph' && graphEl) {
      const anim = graphEl.animate([{ transform: 'none' }, { transform: `translateX(${-dir * 100}%)` }], {
        duration: SLIDE_MS,
        easing: SLIDE_EASE,
      })
      anim.onfinish = () => {
        if (nav.view !== 'graph') graphOn = false
      }
    }
  })
  async function refreshHealth() {
    try {
      const next = healthFrom(await fetchHealth())
      if (health.webdav !== 'unknown' && health.webdav !== next.webdav) invalidateAttachmentLiveFlags()
      health = next
    } catch {
      health = healthOffline()
    }
  }
  /** Boots data loading and live updates. Only runs once authenticated. */
  function startApp() {
    nav.start()
    void refreshServerLimits().catch(() => {}).then(() => load())
    refreshHealth()
    const tick = setInterval(() => {
      nowMs = Date.now()
    }, 1000)
    const healthTick = setInterval(refreshHealth, 5000)
    const stop = subscribeQuestEvents(
      (msg) => {
        if (msg?.type === 'hello' && msg.pending_focus != null) {
          selectQuestFromUi(msg.pending_focus)
          return
        }
        if (msg?.type === 'ui_focus_quest' && msg.quest_id != null) {
          selectQuestFromUi(msg.quest_id)
          return
        }
        if (msg?.type === 'quests_changed' && String(msg.kind ?? '').startsWith('graph_layout_')) {
          window.dispatchEvent(new CustomEvent('quests:layout', { detail: msg })); return
        }
        // A runner, a script or another tab wrote a value: the open tables and texts read again; nothing else moved.
        if (msg?.type === 'quests_changed' && msg.kind === 'values_changed') return void touchValues(ANY_HOST)
        // Another tab, the API or MCP changed a workspace (name, colour, icon): the switcher rereads the list.
        if (msg?.type === 'quests_changed' && msg.kind === 'workspace_updated') return void loadWorkspaceList()
        if (msg?.type === 'quests_changed') {
          if (msg.kind === 'event_updated' || msg.kind === 'event_deleted') {
            window.dispatchEvent(new CustomEvent('quests:events-changed'))
          }
          if (msg.quest_id != null && msg.source && msg.source !== 'web') {
            desk.noteRemote(msg.quest_id)
          }
          void load({ silent: true })
          if (NOTE_VIEWS.has(nav.view)) void reloadNotes().then(rememberNotes)
          else invalidateNotes()
          if (nav.view === 'attachments') void reloadAttachments()
          else invalidateAttachmentLiveFlags()
          if (nav.view === 'history') historyNonce += 1; else if (nav.view === 'graph') graphNonce += 1
        }
      },
      {
        onStatus: (s) => (liveStatus = s),
        // The socket missed events while it was down or the tab was hidden.
        onResync: () => {
          void load({ silent: true }); void refreshTemplates(); void refreshHealth()
          if (!NOTE_VIEWS.has(nav.view)) invalidateNotes()
          if (nav.view !== 'attachments') invalidateAttachmentLiveFlags()
          touchValues(ANY_HOST)
          if (nav.view === 'history') historyNonce += 1; else if (nav.view === 'graph') graphNonce += 1
          window.dispatchEvent(new CustomEvent('quests:layouts-resync'))
        },
      },
    )
    return () => {
      clearInterval(tick)
      clearInterval(healthTick)
      stop()
    }
  }
  function onAuthenticated(name: string) {
    username = name
    authed = true
    stopApp = startApp()
  }
  async function doLogout() {
    navigationScope(true)
    try {
      await apiLogout()
    } catch {
      /* dropping the session locally is what matters */
    }
    if (stopApp) stopApp()
    stopApp = null
    resetQuestCache()
    resetNoteCache()
    resetAttachmentCache()
    resetRepositorySession()
    nav.selectedId = null
    nav.selectedNoteId = null
    nav.selectedAttachmentId = null
    authed = false
  }
  onMount(() => {
    void refreshTemplates()
    // Native hosts select a landing tab without reloading the page.
    // Touch gestures within the SPA are handled by tabSwipe.
    window.questsNav = {
      setTab: (name: any) => setView(name),
      currentTab: () => nav.view,
    }
    setOpenTarget((t) => {
      nav.openTarget(t)
    })
    applyTheme(loadSavedTheme())
    // A 401 from any later call means the session lapsed — fall back to login.
    setUnauthorizedHandler(() => {
      resetRepositorySession()
      if (authed === false) return
      if (stopApp) stopApp()
      stopApp = null
      authed = false
    })

    const refreshContent = () => { void load({ silent: true }); void refreshTemplates() }
    window.addEventListener('quests:content-changed', refreshContent)
    let cancelled = false
    ;(async () => {
      if (inviteToken) return // the invitation screen owns the page
      let state
      try {
        state = await fetchAuthState()
      } catch {
        // Auth state is unreachable; treat as open so a local instance with a
        // temporarily unhappy API still renders its usual error banner.
        state = { auth_required: false, authenticated: true }
      }
      if (cancelled) return
      authRequired = !!state.auth_required
      if (state.auth_required && !state.authenticated) {
        authed = false
        loading = false
        return
      }
      username = state.username ?? ''
      authed = true
      if (state.auth_required && state.workspace_id === 0) {
        noWorkspace = true
        loading = false
        return
      }
      stopApp = startApp()
    })()

    return () => {
      cancelled = true
      window.removeEventListener('quests:content-changed', refreshContent)
      if (stopApp) stopApp()
      stopApp = null
    }
  })

  $effect(() => {
    nav.selectedId
    desk.kbStepId = null
  })

  // Keyboard control (design: note=76). The dispatcher itself stays silent in
  // text fields, modals and context menus, so these only run on the bare page.
  $effect(() => {
    const unregister = registerHotkeys([
      {
        id: 'tabs',
        group: 'Вкладки',
        label: TAB_ORDER.slice(0, 9).map((v) => VIEW_TABS[v].label.toLowerCase()).join(', '),
        keys: `1–${Math.min(9, TAB_ORDER.length)}`,
        codes: TAB_ORDER.slice(0, 9).flatMap((_, i) => [`Digit${i + 1}`, `Numpad${i + 1}`]),
        run: (event: { code: string|any[] }) => {
          const i = Number(event.code.slice(-1)) - 1
          if (TAB_ORDER[i] === nav.view) return false
          setView(TAB_ORDER[i])
        },
      },
      {
        id: 'open-quest',
        group: 'Окна',
        label: 'Новый квест',
        keys: 'N',
        codes: ['KeyN'],
        run: () => desk.openCreate(),
      },
      {
        id: 'open-questline',
        group: 'Окна',
        label: 'Новый квестлайн',
        keys: 'L',
        codes: ['KeyL'],
        run: () => desk.openCreateQuestline(),
      },
      {
        id: 'open-templates',
        group: 'Окна',
        label: 'Шаблоны',
        keys: 'T',
        codes: ['KeyT'],
        run: () => openTemplates(),
      },
      {
        id: 'open-assistant',
        group: 'Окна',
        label: 'Ассистент',
        keys: 'A',
        codes: ['KeyA'],
        run: () => (assistantOpen = true),
      },
      {
        id: 'open-settings',
        group: 'Окна',
        label: 'Настройки',
        keys: ',',
        codes: ['Comma'],
        run: () => openSettings(),
      },
      {
        id: 'open-help',
        group: 'Окна',
        label: 'Справка по клавишам',
        keys: '?',
        codes: ['Slash'],
        shift: true,
        run: () => openSettings({ section: 'hotkeys' }),
      },
      {
        id: 'list-down',
        group: 'Список',
        label: 'Следующая строка (квест, группа, заметка)',
        keys: '↓  J',
        codes: ['ArrowDown', 'KeyJ'],
        when: () => ['journal', 'notes'].includes(nav.view),
        run: () => moveRow(1),
      },
      {
        id: 'list-up',
        group: 'Список',
        label: 'Предыдущая строка',
        keys: '↑  K',
        codes: ['ArrowUp', 'KeyK'],
        when: () => ['journal', 'notes'].includes(nav.view),
        run: () => moveRow(-1),
      },
      {
        id: 'list-expand',
        group: 'Список',
        label: 'Развернуть группу',
        keys: '→',
        codes: ['ArrowRight'],
        when: () => ['journal', 'notes'].includes(nav.view),
        run: () => foldRow(true),
      },
      {
        id: 'list-collapse',
        group: 'Список',
        label: 'Свернуть группу',
        keys: '←',
        codes: ['ArrowLeft'],
        when: () => ['journal', 'notes'].includes(nav.view),
        run: () => foldRow(false),
      },
      {
        id: 'step-prev',
        group: 'Шаги открытого квеста',
        label: 'Предыдущий шаг',
        keys: '[',
        codes: ['BracketLeft'],
        when: () => nav.view === 'journal' && !!selected?.steps?.length,
        run: () => desk.kbMoveStep(-1),
      },
      {
        id: 'step-next',
        group: 'Шаги открытого квеста',
        label: 'Следующий шаг',
        keys: ']',
        codes: ['BracketRight'],
        when: () => nav.view === 'journal' && !!selected?.steps?.length,
        run: () => desk.kbMoveStep(1),
      },
      {
        id: 'step-plus',
        group: 'Шаги открытого квеста',
        label: 'Прогресс шага +1',
        keys: '+',
        codes: ['Equal', 'NumpadAdd'],
        shift: 'any',
        when: () => nav.view === 'journal' && !!selected?.steps?.length,
        run: () => desk.kbBumpStep(1),
      },
      {
        id: 'step-minus',
        group: 'Шаги открытого квеста',
        label: 'Прогресс шага −1',
        keys: '−',
        codes: ['Minus', 'NumpadSubtract'],
        when: () => nav.view === 'journal' && !!selected?.steps?.length,
        run: () => desk.kbBumpStep(-1),
      },
      {
        id: 'step-toggle',
        group: 'Шаги открытого квеста',
        label: 'Завершить шаг (повторно — вернуть на единицу назад)',
        keys: 'Пробел',
        codes: ['Space'],
        when: () => nav.view === 'journal' && !!selected?.steps?.length,
        run: () => desk.kbToggleStep(),
      },
      {
        id: 'clear-selection',
        group: 'Список',
        label: 'Снять выделение квестов, затем выбор квеста',
        keys: 'Esc',
        codes: ['Escape'],
        when: () => nav.view === 'journal' && (desk.multi.size > 0 || nav.selectedId != null),
        run: () => (desk.multi.size > 0 ? desk.multi.clear() : clearSelectedQuest()),
      },
    ])
    const detach = installHotkeys()
    return () => {
      detach()
      unregister()
    }
  })
</script>
<svelte:window onpopstate={() => nav.onPopState()} />

{#if inviteToken}
  <InviteScreen token={inviteToken} />
{:else if noWorkspace}
  <NoWorkspaceScreen />
{:else if authed === false}
  <LoginScreen {onAuthenticated} />
{:else if authed === null}
  <div class="boot-gate"></div>
{:else}
<div class="journal">
  <JournalHeader
    view={nav.view}
    {liveStatus}
    {health}
    onViewChange={(v) => setView(v)}
    canManageWorkspaces={!!username}
    onOpenSettings={openSettings}
    onOpenTemplates={openTemplates}
    onOpenSecrets={() => openSecrets()}
    onOpenTags={openTags}
    onOpenTrash={() => openSettings({ section: 'trash' })}
    onOpenCreateQuestline={desk.openCreateQuestline}
    onOpenCreateQuest={() => desk.openCreate()}
    onOpenAssistant={() => (assistantOpen = true)}
  />

  {#if error}
    <p class="banner-error" role="alert">{error}</p>
  {/if}

  <ToastHost />

  <div class="journal__stage" use:tabSwipe={onTabSwipe}>
  {#key nav.view}
  <div
    class="journal__viewport"
    in:slideTab={{ dir: nav.navDir }}

  >
  {#if nav.view === 'calendar'}
    <CalendarPage labels={refLabels} onRef={onJournalRef} onSelectQuest={selectQuestFromUi} onCreateQuest={(eventId) => desk.openCreate({ event_id: eventId })} onOpenHistory={openHistoryDay} onQuestContextMenu={(event, id) => desk.menu.openQuest(event, { id })} onChanged={() => load({ silent: true })} />
  {:else if nav.view === 'notes'}
    <div class="journal__notes">
      <NotesPage
        {questlines}
        selectedId={nav.selectedNoteId}
        historyIds={nav.recentNotes} historyCount={nav.noteHistory.length}
        historyIndex={nav.noteHistoryIndex}
        onHistory={nav.goNoteHistory} onDismissHistory={(id) => nav.dismissRecentNote(id)}
        labels={refLabels}
        onSelect={(id) => selectNoteFromUi(id)}
        onChanged={() => load({ silent: true })}
        onRef={onJournalRef}
        onOpenSecrets={(id) => openSecrets({ kind: 'note', id })}
        onOpenGraph={openGraph}
      />
    </div>
  {:else if nav.view === 'graph'}
    <!-- drawn below, outside the keyed viewport -->
  {:else if nav.view === 'runners'}
    <div class="journal__runners">
      <RunnersPage active={nav.view === 'runners'} />
    </div>
  {:else if nav.view === 'scripts'}
    <div class="journal__scripts"><ScriptsPage active={nav.view === 'scripts'} /></div>
  {:else if nav.view === 'hooks'}
    <div class="journal__hooks">
      <HooksPage active={nav.view === 'hooks'} onOpenQuest={(id) => selectQuestFromUi(id)} />
    </div>
  {:else if nav.view === 'templates'}
    <div class="journal__templates">
      <TemplatesHub
        focusId={templatesFocusId}
        focusEventId={templatesFocusEventId}
        onClose={() => {
          nav.setView('journal')
          templatesFocusId = null
          templatesFocusEventId = null
        }}
        onChanged={() => {
          void load({ silent: true })
          void refreshTemplates()
        }}
        onOpenEvent={(id) => onJournalRef('event', id)}
        onOpenSecrets={(id) => openSecrets({ kind: 'template', id })}
      />
    </div>
  {:else if nav.view === 'trash'}
    <div class="journal__review-page"><h1>Корзина</h1><TrashSection /></div>
  {:else if nav.view === 'runs'}
    <div class="journal__runs"><RunsPage active={nav.view === 'runs'} /></div>
  {:else if nav.view === 'history'}
    <div class="journal__history">
      <HistoryPage
        active={nav.view === 'history'}
        nonce={historyNonce}
        {categories}
        {questlines}
        onOpen={onJournalRef}
      />
    </div>
  {:else if nav.view === 'repositories'}
    <RepositoriesBlock />
  {:else if nav.view === 'attachments'}
    <div class="journal__attachments">
      <AttachmentsPage
        {questlines}
        selectedId={nav.selectedAttachmentId}
        onSelect={(id) => selectAttachmentFromUi(id)}
        onOpenOwner={onJournalRef}
        onOpenGraph={openGraph}
        onChanged={() => load({ silent: true })}
      />
    </div>
  {:else}
    <JournalPage
      {loading}
      {categories}
      {questlines}
      {onQuestlineChange}
      selectedId={nav.selectedId}
      {selected}
      {nowMs}
      labels={refLabels}
      kbStepId={desk.kbStepId}
      statusBusy={desk.statusBusy}
      deleting={desk.del.questBusy}
      stepBusyId={desk.stepBusyId}
      stepEditId={desk.stepEditId}
      stepEditValue={desk.stepEditValue}
      onSelect={(id) => selectQuestFromUi(id)}
      pickedIds={desk.multi.picked}
      onRowClick={(e, id, order) => desk.multi.click(e, id, order)}
      onClearPicked={() => desk.multi.clear()}
      onSelectAll={(ids) => desk.multi.selectAll(ids)}
      onTogglePin={desk.togglePin}
      onQuestContextMenu={desk.menu.openQuest}
      onLineContextMenu={desk.menu.openLine}
      onStepContextMenu={desk.menu.openStep}
      onOpenGraph={openGraph}
      onToggleCompleted={desk.toggleCompleted}
      onOpenEdit={(q) => desk.openEdit(q)}
      onRequestDelete={desk.requestDeleteSelected}
      onBumpStep={desk.bumpStep}
      onBeginEditStep={desk.beginEditStep}
      onStepEditKeydown={desk.onStepEditKeydown}
      onStepEditBlur={desk.onStepEditBlur}
      onStepEditInput={(v) => (desk.stepEditValue = v)}
      consumeRemoteEdit={desk.consumeRemoteEdit}
      onRef={onJournalRef} onCreate={() => desk.openCreate()}
    />
  {/if}
  </div>
  {/key}
  <!-- The map stays mounted once opened (just hidden), so coming back is instant and keeps its nav.view. -->
  {#if graphSeen}
    <div class="journal__viewport journal__viewport--keep" bind:this={graphEl} style:display={graphOn ? undefined : 'none'}>
    <div class="journal__graph">
      <GraphPage
        active={nav.view === 'graph'}
        rootType={nav.graphRoot.type}
        rootId={nav.graphRoot.id}
        nonce={graphNonce}
        rootNonce={nav.graphVisit}
        {questlines} labels={refLabels}
        onCenter={onGraphCenter}
        onOpen={onGraphOpen} centerHistory={nav.recentCenters}
      />
    </div>
    </div>
  {/if}

  </div>
</div>

<JournalOverlays {desk} {questlines} {selected} />

<SecretsModal
  open={secretsOpen}
  owner={secretsOwner}
  {questlines}
  labels={refLabels}
  onClose={() => (secretsOpen = false)}
/>

<TagsModal open={tagsOpen} onClose={() => (tagsOpen = false)} />

<SettingsModal
  open={settingsOpen}
  onClose={() => (settingsOpen = false)}
  {health}
  {liveStatus}
  {username}
  section={settingsSection}
  onLogout={authRequired ? doLogout : null}
/>

<ActionAssistantModal
  open={assistantOpen}
  {questlines}
  onClose={() => (assistantOpen = false)}
  onApplied={() => load({ silent: true })}
/>
{/if}

<ImageViewer />
<AudioPlayerHost onOpenAttachment={(id) => selectAttachmentFromUi(id)} onOpenOwner={(kind, id) => onJournalRef(kind, id)} onShowMap={() => setView('graph')} />

<style>
  .journal__review-page { height: 100%; overflow: auto; padding: 1rem; }
  /* Blank canvas while auth is probed — no login/journal flash. */
  .boot-gate { min-height: 100vh; background: var(--color-bg); }
</style>
