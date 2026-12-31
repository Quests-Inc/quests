<script lang="ts">
  import { onMount } from 'svelte'
  import { renderMermaidSource } from '@/shared/lib/markdownMermaid.ts'
  import { THEMES, currentThemeId } from '@/shared/lib/theme.ts'

  export type DagStep = {
    id: number
    title: string
    status?: string
    done?: boolean
    blocked?: boolean
    blocked_by_failed?: boolean
    depends_on_ids?: number[]
    wait_previous?: boolean
    run_status?: string | null
  }

  let {
    steps = [],
    hoveredStepId = null,
    onHover,
    onSelect,
  }: {
    steps: DagStep[]
    hoveredStepId?: number | null
    onHover?: (stepId: number | null) => void
    onSelect?: (stepId: number) => void
  } = $props()

  let host: HTMLDivElement | null = $state(null)
  let themeTick = $state(0)
  let renderSeq = 0

  function escapeLabel(raw: string): string {
    const trimmed = (raw || '').trim()
    const short = trimmed.length > 36 ? `${trimmed.slice(0, 35)}…` : trimmed
    return short.replace(/["`<>]/g, ' ').replace(/\s+/g, ' ')
  }

  function stepClass(s: DagStep): string {
    if (s.run_status === 'running') return 'stRunning'
    if (s.status === 'failed') return 'stFailed'
    if (s.status === 'skipped') return 'stSkipped'
    if (s.status === 'done' || s.done) return 'stDone'
    if (s.blocked_by_failed) return 'stBlockedFail'
    if (s.blocked) return 'stBlocked'
    return 'stReady'
  }

  function buildMermaid(list: DagStep[], isLight: boolean): string {
    const lines: string[] = ['flowchart LR']
    const byId = new Map(list.map((s) => [s.id, s]))
    for (const s of list) {
      const label = escapeLabel(s.title)
      const cls = stepClass(s)
      if (s.status === 'skipped') {
        // Capsule + dashed border + italic to visually separate skipped from untouched/blocked steps.
        lines.push(`  s${s.id}(["${label}"]):::${cls}`)
      } else {
        lines.push(`  s${s.id}["${label}"]:::${cls}`)
      }
    }
    for (let i = 0; i < list.length; i++) {
      const s = list[i]
      const deps =
        s.depends_on_ids && s.depends_on_ids.length > 0
          ? s.depends_on_ids
          : s.wait_previous && i > 0
            ? [list[i - 1].id]
            : []
      for (const dep of deps) {
        const parent = byId.get(dep)
        if (parent && dep !== s.id) {
          const arrow = parent.status === 'skipped' ? '-.->' : '-->'
          lines.push(`  s${dep} ${arrow} s${s.id}`)
        }
      }
    }
    if (isLight) {
      lines.push('  classDef stReady fill:#e8f1ff,stroke:#2f6feb,stroke-width:2px,color:#1a1a1a')
      lines.push('  classDef stRunning fill:#e6f6f2,stroke:#1f8a70,stroke-width:2.5px,color:#103a30')
      lines.push('  classDef stDone fill:#eaf5e6,stroke:#4f8a2d,stroke-width:1.5px,color:#2d5218')
      lines.push('  classDef stFailed fill:#fdecea,stroke:#c43c2f,stroke-width:2px,color:#7c1f16')
      lines.push('  classDef stSkipped fill:none,stroke:#9a8f7a,stroke-width:1.25px,stroke-dasharray:5 4,color:#7d7463,font-style:italic')
      lines.push('  classDef stBlocked fill:#ececec,stroke:#b8b8b8,stroke-width:1px,color:#666666')
      lines.push('  classDef stBlockedFail fill:#faf0ef,stroke:#b9736b,stroke-dasharray:3 3,color:#7c4741')
    } else {
      lines.push('  classDef stReady fill:#1f3045,stroke:#5aa2ff,stroke-width:2px,color:#e6f0ff')
      lines.push('  classDef stRunning fill:#1a3832,stroke:#4ec9a8,stroke-width:2.5px,color:#dffaf2')
      lines.push('  classDef stDone fill:#22331c,stroke:#7a9e3a,stroke-width:1.5px,color:#cfe3a8')
      lines.push('  classDef stFailed fill:#3d1d1a,stroke:#d95b4b,stroke-width:2px,color:#ffd5cf')
      lines.push('  classDef stSkipped fill:none,stroke:#8b816e,stroke-width:1.25px,stroke-dasharray:5 4,color:#9a907d,font-style:italic')
      lines.push('  classDef stBlocked fill:#252525,stroke:#484848,stroke-width:1px,color:#8c8c8c')
      lines.push('  classDef stBlockedFail fill:#322120,stroke:#8f4a43,stroke-dasharray:3 3,color:#b88680')
    }
    return lines.join('\n')
  }

  function extractStepId(el: Element): number | null {
    const id = el.getAttribute('id') || ''
    const m = /(?:^|-)s(\d+)(?:-|$)/.exec(id)
    if (!m) return null
    const n = Number(m[1])
    return Number.isFinite(n) ? n : null
  }

  function syncHoverClass(root: HTMLElement | null, id: number | null) {
    if (!root) return
    for (const node of root.querySelectorAll('g.node')) {
      const sid = extractStepId(node)
      node.classList.toggle('step-dag__node--hover', sid != null && sid === id)
    }
  }

  onMount(() => {
    const onTheme = () => {
      themeTick += 1
    }
    document.addEventListener('quests-theme', onTheme)
    return () => document.removeEventListener('quests-theme', onTheme)
  })

  let diagramSource = $derived.by(() => {
    void themeTick
    const scheme = THEMES.find((t) => t.id === currentThemeId())?.scheme
    return buildMermaid(steps, scheme === 'light')
  })

  $effect(() => {
    const src = diagramSource
    const container = host
    if (!container) return
    const seq = ++renderSeq
    void renderMermaidSource(src).then((svg) => {
      if (seq !== renderSeq || !container) return
      if (!svg) {
        container.innerHTML = ''
        return
      }
      container.innerHTML = svg
      for (const node of container.querySelectorAll('g.node')) {
        const sid = extractStepId(node)
        if (sid == null) continue
        node.setAttribute('role', 'button')
        node.setAttribute('tabindex', '0')
        node.classList.add('step-dag__node')
        node.addEventListener('pointerenter', () => onHover?.(sid))
        node.addEventListener('pointerleave', () => onHover?.(null))
        node.addEventListener('click', () => onSelect?.(sid))
      }
      syncHoverClass(container, hoveredStepId)
    })
  })

  $effect(() => {
    syncHoverClass(host, hoveredStepId)
  })
</script>

<div class="step-dag" aria-label="Граф зависимостей шагов">
  <div class="step-dag__canvas" bind:this={host}></div>
</div>

<style>
  .step-dag {
    margin: 0.35rem 0 0.6rem;
    padding: 0.55rem 0.65rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg-subtle, rgba(255, 255, 255, 0.02));
    overflow-x: auto;
  }

  .step-dag__canvas :global(svg) {
    display: block;
    max-width: 100%;
    height: auto;
    margin: 0 auto;
  }

  .step-dag__canvas :global(.step-dag__node) {
    cursor: pointer;
    transition: filter 120ms ease, opacity 120ms ease;
  }

  .step-dag__canvas :global(.step-dag__node--hover) {
    filter: brightness(1.22) drop-shadow(0 0 6px var(--color-accent, #5aa2ff));
  }
</style>
