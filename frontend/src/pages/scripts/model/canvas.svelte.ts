// Поле редактора: камера и жесты берём у карты (createGraphGestures), здесь — то, чего у карты нет:
// ноды скрипта как карточки, связь протягиванием от выхода ко входу, клавиши, миникарта и «вписать».
import { untrack } from 'svelte'

import { fitCamera, minimapModel } from '@/entities/graph'
import { NODE_W, type ScriptNodeView, viewNodes } from '@/entities/script'
import type { End, Graph } from '@/shared/api/scriptgraph.gen.ts'
import { createGraphGestures, handleCanvasKey } from '@/widgets/graph-canvas'

import type { ScriptEditor } from './editor.svelte.ts'

/** A link in hand: `from` is the output it comes from; `detached` is the edge a grab took it from (−1 when it is a new
 * link), `origin` the input it came from (where a drop without a move puts it back). */
type Pending = {
  from: End
  cursor: { x: number; y: number }
  start: { x: number; y: number }
  moved: boolean
  detached: number
  origin: End | null
}

export function createCanvas(ed: ScriptEditor) {
  let el = $state<HTMLElement | null>(null)
  let views = $state<ScriptNodeView[]>([])
  let selectMode = $state(false)
  let full = $state(false)
  let pending = $state<Pending | null>(null)
  let size = $state({ w: 0, h: 0 })
  let fitted: number | null = null
  // The camera follows the stage's size until the user takes it over (pan, zoom, or the fit button hands it back).
  let manual = false
  let bgDown: { x: number; y: number } | null = null
  let added = 0

  // Where the gestures report that nodes were dragged: written back to the graph as one step.
  const saved = new Map<string, { x: number; y: number }>()
  saved.set = (key, pos) => {
    const v = views.find((n) => n.key === key)
    if (v) ed.moved({ id: v.id, x: pos.x, y: pos.y, w: v.w, h: v.h })
    return saved
  }

  const gest = createGraphGestures({
    getStage: () => el,
    nodes: () => views as never,
    nodeMap: () => new Map(views.map((n) => [n.key, n])) as never,
    touchView: () => {},
    isLinking: () => false,
    finishLink: () => {},
    setLinkCursor: () => {},
    selectMode: () => selectMode,
    enterSelect: () => {
      selectMode = true
    },
    getPicked: () => ed.picked,
    setPicked: (s) => {
      ed.picked = s
    },
    getSaved: () => saved,
    select: (n) => ed.select((n as unknown as ScriptNodeView).id),
  })

  /**
   * Rebuild the node views from the graph (call from an effect: it depends on the graph, the ports and the stage size).
   * What it writes is read without being tracked, or the effect would re-run on its own result.
   */
  function sync() {
    const next = viewNodes(ed.graph, ed.portsOf, ed.meta, ed.collapsed)
    const sized = size.w > 0
    untrack(() => {
      views = next
      if (el && sized && next.length && ed.scriptId !== fitted) {
        fitted = ed.scriptId
        manual = false
        fit()
      }
    })
  }

  /** Follow the field's size (call from an effect: only `el` is tracked, what the observer writes is not). */
  function watchSize() {
    const node = el
    if (!node) return
    return untrack(() => {
      const read = () => {
        size = { w: node.clientWidth, h: node.clientHeight }
        if (!manual && views.length) fit()
      }
      read()
      if (typeof ResizeObserver === 'undefined') return
      const ro = new ResizeObserver(read)
      ro.observe(node)
      return () => ro.disconnect()
    })
  }

  function fit() {
    const cam = fitCamera(views, size)
    if (cam) gest.cam = cam
  }
  const refit = () => {
    manual = false
    fit()
  }

  const view = (id: number) => views.find((n) => n.id === id)

  function startLink(from: End, e: PointerEvent) {
    e.stopPropagation()
    e.preventDefault()
    pending = {
      from,
      cursor: gest.worldAt(e),
      start: { x: e.clientX, y: e.clientY },
      moved: false,
      detached: -1,
      origin: null,
    }
    el?.setPointerCapture(e.pointerId)
  }

  /** A pointer down on an occupied input picks the wire up: dropped on the field it is gone, on another input it is moved. */
  function grabInput(node: number, port: string, e: PointerEvent) {
    const idx = ed.graph.edges.findIndex((x) => x.to.node === node && x.to.port === port)
    if (idx < 0) return // an empty input: nothing to pick up
    // Several wires into one multi input: which one a grab would take is not for us to guess.
    const multi = ed.portsOf(node)?.inputs.find((p) => p.name === port)?.multi
    if (multi && ed.graph.edges.some((x, i) => i !== idx && x.to.node === node && x.to.port === port)) return
    e.stopPropagation()
    e.preventDefault()
    pending = {
      from: ed.graph.edges[idx].from,
      cursor: gest.worldAt(e),
      start: { x: e.clientX, y: e.clientY },
      moved: false,
      detached: idx,
      origin: { node, port },
    }
    el?.setPointerCapture(e.pointerId)
  }

  async function finishLink(to: End) {
    const p = pending
    pending = null
    if (!p) return
    if (p.detached >= 0) await ed.relink(p.detached, p.from, to)
    else await ed.link(p.from, to)
  }

  function onWheel(e: WheelEvent) {
    manual = true
    gest.onWheel(e)
  }

  function onBgDown(e: PointerEvent) {
    manual = true
    bgDown = e.button !== 0 || (e.target as Element).closest('[data-gkey]') ? null : { x: e.clientX, y: e.clientY }
    gest.onBgDown(e)
  }

  function onMove(e: PointerEvent) {
    gest.onMove(e)
    const p = pending
    if (p)
      pending = {
        ...p,
        cursor: gest.worldAt(e),
        moved: p.moved || Math.hypot(e.clientX - p.start.x, e.clientY - p.start.y) > 4,
      }
  }

  async function onUp(e: PointerEvent) {
    const p = pending
    if (p) {
      const target = document.elementFromPoint(e.clientX, e.clientY)?.closest('[data-in]')
      if (target instanceof HTMLElement && target.dataset.node) {
        const to: End = { node: Number(target.dataset.node), port: target.dataset.in as string }
        // A grab dropped where it came from, or a plain click on that input: the wire goes back.
        if (p.detached >= 0 && p.origin && to.node === p.origin.node && to.port === p.origin.port) pending = null
        else await finishLink(to)
      } else if (p.moved) {
        pending = null
        if (p.detached >= 0) await ed.removeEdge(p.detached) // dropped away: the wire is off
      } else if (p.detached >= 0) {
        pending = null // a grab that went nowhere: the wire stays
      } // a plain click on an output keeps the link pending until an input is clicked
    }
    // A click on the bare field (not a drag) drops the selection and an unfinished link.
    if (
      bgDown &&
      Math.hypot(e.clientX - bgDown.x, e.clientY - bgDown.y) < 4 &&
      !target(e) &&
      !(e.ctrlKey || e.metaKey)
    ) {
      ed.select(null)
      ed.picked = new Set()
      pending = null
    }
    bgDown = null
    gest.onUp(e)
  }

  // A drop that landed on a port is not a click on the field.
  const target = (e: PointerEvent) => document.elementFromPoint(e.clientX, e.clientY)?.closest('[data-in], [data-out]')

  function onKey(e: KeyboardEvent) {
    handleCanvasKey(e, {
      linking: pending != null,
      selectMode,
      full,
      cancelLink: () => {
        pending = null
      },
      toggleSelect: () => {
        selectMode = !selectMode
      },
      toggleFull: () => {
        full = !full
      },
      fit: refit,
      zoom: (dir) => {
        manual = true
        gest.zoomStep(dir)
      },
      undo: ed.undo,
      redo: ed.redo,
      selectAll: () => {
        selectMode = true
        ed.picked = new Set(views.map((n) => n.key))
      },
      remove: () => void ed.remove(),
    })
  }

  /** Put a new node near the middle of what is on screen. */
  function addAtCenter(type: string) {
    const r = el?.getBoundingClientRect()
    const c = r ? gest.worldAt({ clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 }) : { x: 120, y: 120 }
    const jitter = (added++ % 6) * 26
    return ed.add(type, c.x - NODE_W / 2 + jitter, c.y - 50 + jitter)
  }

  /** Put a new node where the pointer was (right-click menu): its top-left corner under the cursor. */
  function addAtPoint(type: string, at: { clientX: number; clientY: number }) {
    const w = gest.worldAt(at)
    return ed.add(type, w.x, w.y)
  }

  /** Put another graph where the pointer was (right-click menu). */
  function insertAtPoint(extra: Graph, at: { clientX: number; clientY: number }) {
    const w = gest.worldAt(at)
    return ed.insert(extra, w.x, w.y)
  }

  /** Middle of the minimap becomes the middle of the field. */
  function miniGo(e: { currentTarget: HTMLElement; clientX: number; clientY: number }) {
    const m = mini
    if (!m) return
    const r = e.currentTarget.getBoundingClientRect()
    const wx = (e.clientX - r.left) / m.sc + m.x0
    const wy = (e.clientY - r.top) / m.sc + m.y0
    gest.cam = { ...gest.cam, x: size.w / 2 - wx * gest.cam.k, y: size.h / 2 - wy * gest.cam.k }
  }

  const mini = $derived(minimapModel({ nodes: views as never, ready: views.length > 0, cam: gest.cam, stage: size }))

  return {
    gest,
    get el() {
      return el
    },
    set el(v: HTMLElement | null) {
      el = v
    },
    get views() {
      return views
    },
    get pending() {
      return pending
    },
    /** what the link in hand is: a new one, or a wire picked up from an input (for the hint) */
    get pendingMode() {
      return pending ? (pending.detached >= 0 ? 'grab' : 'link') : null
    },
    get selectMode() {
      return selectMode
    },
    get mini() {
      return mini
    },
    get full() {
      return full
    },
    toggleSelect: () => {
      selectMode = !selectMode
    },
    toggleFull: () => {
      full = !full
    },
    view,
    sync,
    watchSize,
    fit: refit,
    startLink,
    grabInput,
    cancelLink: () => {
      pending = null
    },
    finishLink,
    onBgDown,
    onWheel,
    onMove,
    onUp,
    onKey,
    addAtCenter,
    addAtPoint,
    insertAtPoint,
    miniGo,
  }
}

export type Canvas = ReturnType<typeof createCanvas>
