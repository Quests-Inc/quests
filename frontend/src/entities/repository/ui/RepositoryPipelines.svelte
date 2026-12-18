<script lang="ts">
  import { listRepositoryPipelines, type PipelineQuest, type PipelineStep } from '@/shared/api/repositories.ts'
  import { openTarget } from '@/shared/lib/openTarget.ts'
  import { ago } from '@/shared/lib/time.ts'
  import EmptyState from '@/shared/ui/EmptyState.svelte'
  import Icon from '@/shared/ui/Icon.svelte'

  let { repoId }: { repoId: number } = $props()

  let items = $state<PipelineQuest[]>([])
  let loading = $state(true)
  let error = $state('')
  let openLogs = $state<Record<number, boolean>>({})

  const STATUS_LABEL: Record<string, string> = {
    active: 'идёт',
    completed: 'успех',
    failed: 'ошибка',
    expired: 'истёк',
    frozen: 'пауза',
    archived: 'архив',
  }

  function stepState(s: PipelineStep): 'done' | 'fail' | 'run' | 'wait' {
    if (s.done) return 'done'
    if (s.run_status === 'fail' || s.job?.state === 'fail' || s.job?.state === 'timeout') return 'fail'
    if (s.job?.state === 'leased' || s.job?.state === 'running' || s.job?.state === 'queued') return 'run'
    return 'wait'
  }

  function stepLog(s: PipelineStep): string {
    const j = s.job
    if (!j) return ''
    if (j.state === 'leased' || j.state === 'running') {
      return j.log_tail || ''
    }
    const parts = [j.stdout, j.stderr].filter((x) => x && x.trim())
    return parts.join('\n--- stderr ---\n')
  }

  function hasActive(list: PipelineQuest[]): boolean {
    return list.some(
      (q) =>
        q.status === 'active' ||
        q.steps.some((s) => s.job && (s.job.state === 'queued' || s.job.state === 'leased' || s.job.state === 'running'))
    )
  }

  async function load(quiet = false): Promise<void> {
    if (!quiet) loading = true
    error = ''
    try {
      const res = await listRepositoryPipelines(repoId)
      items = res.items ?? []
      // Auto-expand running or failed steps on first load.
      if (!quiet) {
        const next: Record<number, boolean> = {}
        for (const q of items) {
          for (const s of q.steps) {
            const st = stepState(s)
            if (st === 'run' || st === 'fail') next[s.id] = true
          }
        }
        openLogs = next
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      loading = false
    }
  }

  $effect(() => {
    void repoId
    void load()
  })

  $effect(() => {
    if (!hasActive(items)) return
    const t = setInterval((): void => {
      void load(true)
    }, 3000)
    return (): void => {
      clearInterval(t)
    }
  })
</script>

<div class="pipes">
  <div class="pipes__bar">
    <span class="pipes__count">{items.length ? `Запусков: ${items.length}` : ''}</span>
    <button type="button" class="btn btn--ghost pipes__refresh" onclick={() => void load()} disabled={loading}>
      <Icon name="renew" size={14} /> Обновить
    </button>
  </div>

  {#if loading && !items.length}
    <p class="hint" role="status">Загрузка пайплайнов…</p>
  {:else if error}
    <p class="pipes__err" role="alert">{error}</p>
  {:else if !items.length}
    <EmptyState
      variant="panel"
      title="Пайплайнов пока нет"
      hint="Запуски появятся здесь, когда push-событие или скрипт создаст пайплайн-квест для этого репозитория."
    />
  {:else}
    <div class="pipes__list">
      {#each items as q (q.id)}
        <article class="pipe">
          <header class="pipe__head">
            <span class="pipe__status pipe__status--{q.status}">{STATUS_LABEL[q.status] ?? q.status}</span>
            <h2 class="pipe__title">{q.title}</h2>
            {#if q.pipeline_ref}
              <code class="pipe__ref">{q.pipeline_ref}{#if q.pipeline_tip} · {q.pipeline_tip.slice(0, 8)}{/if}</code>
            {/if}
            <span class="pipe__time">{ago(q.created_at)}</span>
            <button
              type="button"
              class="btn btn--ghost pipe__open"
              onclick={() => openTarget({ kind: 'ref', ref: 'quest', id: q.id })}
            >
              Открыть в журнале
            </button>
          </header>

          <ul class="pipe__steps">
            {#each q.steps as s (s.id)}
              {@const st = stepState(s)}
              {@const log = stepLog(s)}
              {@const pct =
                s.job?.progress_total && s.job.progress_total > 0
                  ? Math.round(((s.job.progress_current ?? 0) / s.job.progress_total) * 100)
                  : s.progress_total > 1
                    ? Math.round((s.progress_current / s.progress_total) * 100)
                    : null}
              <li class="pstep">
                <div class="pstep__row">
                  <span class="pstep__dot pstep__dot--{st}" aria-hidden="true"></span>
                  <span class="pstep__title">{s.title}</span>
                  {#if s.run_on}<span class="pstep__runner">{s.run_on}</span>{/if}
                  {#if pct !== null}<span class="pstep__pct">{pct}%</span>{/if}
                  {#if s.job}
                    <button
                      type="button"
                      class="pstep__logbtn"
                      aria-expanded={Boolean(openLogs[s.id])}
                      onclick={() => (openLogs = { ...openLogs, [s.id]: !openLogs[s.id] })}
                    >
                      {openLogs[s.id] ? 'Скрыть лог' : 'Лог'}
                    </button>
                  {/if}
                </div>
                {#if openLogs[s.id] && s.job}
                  <pre class="pstep__log">{log || (st === 'run' ? 'Ожидание вывода раннера…' : 'Вывод пуст.')}</pre>
                {/if}
              </li>
            {/each}
          </ul>
        </article>
      {/each}
    </div>
  {/if}
</div>

<style>
  .pipes {
    display: grid;
    gap: 0.9rem;
    font-family: var(--font-ui);
  }
  .pipes__bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .pipes__count {
    font-size: var(--text-xs, 0.78rem);
    color: var(--color-fg-muted);
  }
  .pipes__refresh {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: var(--text-xs, 0.78rem);
  }
  .pipes__err {
    margin: 0;
    color: var(--color-danger, #b54a3a);
  }
  .pipes__list {
    display: grid;
    gap: 0.9rem;
  }
  .pipe {
    border: 1px solid var(--color-border);
    border-radius: var(--pill-radius, 12px);
    background: var(--color-bg-raised, #141414);
    padding: 0.85rem 1rem;
    display: grid;
    gap: 0.7rem;
  }
  .pipe__head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .pipe__title {
    margin: 0;
    font-size: 0.95rem;
    font-weight: 600;
    flex: 1 1 12rem;
  }
  .pipe__status {
    padding: 0.1rem 0.45rem;
    border-radius: 999px;
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    background: color-mix(in srgb, var(--color-fg-muted) 18%, transparent);
  }
  .pipe__status--completed {
    color: #7a9e3a;
    background: color-mix(in srgb, #7a9e3a 16%, transparent);
  }
  .pipe__status--failed {
    color: var(--color-danger, #b54a3a);
    background: color-mix(in srgb, var(--color-danger, #b54a3a) 16%, transparent);
  }
  .pipe__status--active {
    color: var(--color-accent, #c9a227);
    background: color-mix(in srgb, var(--color-accent, #c9a227) 16%, transparent);
  }
  .pipe__ref {
    font-size: 0.75rem;
    color: var(--color-fg-muted);
  }
  .pipe__time {
    font-size: 0.75rem;
    color: var(--color-fg-muted);
  }
  .pipe__open {
    font-size: 0.75rem;
  }
  .pipe__steps {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.35rem;
  }
  .pstep {
    border: 1px solid color-mix(in srgb, var(--color-border) 60%, transparent);
    border-radius: 8px;
    background: var(--color-bg, #0f0f0f);
    padding: 0.45rem 0.65rem;
    display: grid;
    gap: 0.4rem;
  }
  .pstep__row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
  }
  .pstep__dot {
    flex: 0 0 auto;
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--color-fg-muted, #777);
  }
  .pstep__dot--done {
    background: #7a9e3a;
  }
  .pstep__dot--fail {
    background: var(--color-danger, #b54a3a);
  }
  .pstep__dot--run {
    background: var(--color-accent, #c9a227);
    box-shadow: 0 0 6px var(--color-accent, #c9a227);
  }
  .pstep__title {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 0.85rem;
  }
  .pstep__runner,
  .pstep__pct {
    font-size: 0.72rem;
    color: var(--color-fg-muted);
  }
  .pstep__logbtn {
    padding: 0.15rem 0.45rem;
    border: 1px solid var(--color-border);
    border-radius: 6px;
    background: transparent;
    color: var(--color-fg-muted);
    font: inherit;
    font-size: 0.72rem;
    cursor: pointer;
  }
  .pstep__logbtn:hover {
    color: var(--color-fg);
    border-color: var(--color-accent);
  }
  .pstep__log {
    margin: 0;
    padding: 0.55rem 0.7rem;
    max-height: 16rem;
    overflow: auto;
    border-radius: 6px;
    background: #080808;
    color: #d8d8d8;
    font-family: var(--font-mono, monospace);
    font-size: 0.75rem;
    line-height: 1.45;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
