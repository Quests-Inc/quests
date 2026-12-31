<script lang="ts">
  import Icon from '@/shared/ui/Icon.svelte'
  import RefText from '@/shared/ui/RefText.svelte'
  import { commitStepDescription } from '@/features/inline-prose'
  import { refreshQuests } from '@/entities/quest'
  import { retryQuestStep, skipQuestStep } from '@/shared/api/quests.ts'
  import type { StepRead } from '@/shared/api/journal.gen'
  import type { SourceRunStats } from '@/shared/api/execution.gen.ts'
  import StepAutoChip from './StepAutoChip.svelte'
  import StepDagView from './StepDagView.svelte'
  import StepValues from './StepValues.svelte'

  type QuestStepItem = StepRead

  type QuestWithSteps = {
    id: number
    steps?: QuestStepItem[]
  }

  let {
    quest,
    labels = {},
    questlines = [],
    kbStepId = null,
    stepBusyId = null,
    stepEditId = null,
    stepEditValue = '',
    stepRuns = {},
    stepDisplayDesc = new Map(),
    typingSteps = new Set(),
    onRef,
    onStepContextMenu,
    onBumpStep,
    onBeginEditStep,
    onStepEditInput,
    onStepEditKeydown,
    onStepEditBlur,
  }: {
    quest: QuestWithSteps
    labels?: Record<string, string>
    questlines?: { id: number; title: string; color?: string; icon?: string }[]
    kbStepId?: number | null
    stepBusyId?: number | null
    stepEditId?: number | null
    stepEditValue?: string
    stepRuns?: Record<string, SourceRunStats>
    stepDisplayDesc?: Map<unknown, string>
    typingSteps?: Set<unknown>
    onRef?: (kind: string, id: number) => void
    onStepContextMenu?: (event: MouseEvent, step: QuestStepItem) => void
    onBumpStep: (step: QuestStepItem, delta: number, questId?: number | null) => void
    onBeginEditStep: (step: QuestStepItem, questId?: number | null) => void
    onStepEditInput: (value: string) => void
    onStepEditKeydown: (event: KeyboardEvent, step: QuestStepItem) => void
    onStepEditBlur: (step: QuestStepItem) => void
  } = $props()

  let hoveredStepId = $state<number | null>(null)
  let stepActionBusyId = $state<number | null>(null)
  let showDag = $state<boolean | null>(null)

  function hasAnyDeps(steps?: QuestStepItem[]): boolean {
    return (steps || []).some((s) => (s.depends_on_ids?.length ?? 0) > 0 || Boolean(s.wait_previous))
  }

  function isComplexDag(steps?: QuestStepItem[]): boolean {
    if (!steps?.length) return false
    const outDegree = new Map<number, number>()
    for (let i = 0; i < steps.length; i++) {
      const s = steps[i]
      const deps: number[] =
        s.depends_on_ids && s.depends_on_ids.length > 0
          ? s.depends_on_ids
          : s.wait_previous && i > 0
            ? [steps[i - 1].id]
            : []
      if (deps.length > 1) return true
      for (const d of deps) {
        outDegree.set(d, (outDegree.get(d) ?? 0) + 1)
        if ((outDegree.get(d) ?? 0) > 1) return true
        if (i === 0 || d !== steps[i - 1].id) return true
      }
    }
    return false
  }

  function hasLockedDependents(steps: QuestStepItem[] | undefined, stepId: number): boolean {
    for (let i = 0; i < (steps?.length ?? 0); i++) {
      const s = steps![i]
      if (s.id === stepId) continue
      const deps: number[] =
        s.depends_on_ids && s.depends_on_ids.length > 0
          ? s.depends_on_ids
          : s.wait_previous && i > 0
            ? [steps![i - 1].id]
            : []
      if (!deps.includes(stepId)) continue
      const st = s.status || (s.done ? 'done' : 'pending')
      if (st === 'done' || st === 'skipped' || s.progress_current > 0 || s.run_status === 'running') {
        return true
      }
    }
    return false
  }

  function blockingTitles(steps: QuestStepItem[] | undefined, step: QuestStepItem): string[] {
    const ids: number[] = step.blocked_by ?? []
    if (!ids.length) return []
    const byId = new Map<number, string>((steps || []).map((s) => [s.id, s.title]))
    return ids.map((id) => byId.get(id) || `#${id}`)
  }

  function focusStepRow(stepId: number) {
    hoveredStepId = stepId
    const el = document.getElementById(`step-row-${stepId}`)
    el?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
  }

  async function onRetryStep(questId: number, stepId: number) {
    if (stepActionBusyId != null) return
    stepActionBusyId = stepId
    try {
      await retryQuestStep(questId, stepId)
      await refreshQuests()
    } finally {
      stepActionBusyId = null
    }
  }

  async function onSkipStep(questId: number, stepId: number) {
    if (stepActionBusyId != null) return
    stepActionBusyId = stepId
    try {
      await skipQuestStep(questId, stepId)
      await refreshQuests()
    } finally {
      stepActionBusyId = null
    }
  }

  let anyDeps = $derived(hasAnyDeps(quest?.steps))
  let complexDag = $derived(isComplexDag(quest?.steps))
  let dagVisible = $derived(showDag ?? complexDag)
  let pipe = $derived(anyDeps && !complexDag)
  let stepById = $derived(new Map<number, QuestStepItem>((quest?.steps || []).map((s) => [s.id, s])))
</script>

{#if quest?.steps?.length}
  <div class="step-head">
    <h3 class="block__label">Шаги</h3>
    {#if anyDeps}
      <button
        type="button"
        class="btn btn--ghost btn--icon step-dag-toggle"
        class:step-dag-toggle--on={dagVisible}
        aria-pressed={dagVisible}
        aria-label={dagVisible ? 'Скрыть схему шагов' : 'Показать схему шагов'}
        title={dagVisible ? 'Скрыть схему шагов' : 'Показать схему шагов'}
        onclick={() => (showDag = !dagVisible)}
      >
        <Icon name="flowchart" size={14} />
      </button>
    {/if}
  </div>
  {#if anyDeps && dagVisible}
    <StepDagView
      steps={quest.steps}
      {hoveredStepId}
      onHover={(id) => (hoveredStepId = id)}
      onSelect={focusStepRow}
    />
  {/if}
  <ol class="step-list" class:step-list--pipe={pipe}>
    {#each quest.steps as step, i (step.id)}
      {@const stStatus = step.status || (step.done ? 'done' : 'pending')}
      {@const blocked =
        Boolean(step.blocked) ||
        (Boolean(step.wait_previous) && i > 0 && !quest.steps[i - 1].done && stStatus === 'pending')}
      {@const isFailed = stStatus === 'failed'}
      {@const isSkipped = stStatus === 'skipped'}
      {@const isDone = stStatus === 'done' || Boolean(step.done)}
      {@const isReady = stStatus === 'pending' && !blocked}
      {@const blockNames = blockingTitles(quest.steps, step)}
      {@const blockHint = blockNames.length ? `Ждёт: ${blockNames.join(', ')}` : 'Заблокирован зависимостями'}
      {@const stepDesc = stepDisplayDesc.get(step.id) ?? step.description}
      <li
        id="step-row-{step.id}"
        class="step"
        class:step--done={isDone}
        class:step--failed={isFailed}
        class:step--skipped={isSkipped}
        class:step--blocked={blocked}
        class:step--blocked-fail={Boolean(step.blocked_by_failed)}
        class:step--current={anyDeps && isReady}
        class:step--kb={step.id === kbStepId}
        class:step--hovered={hoveredStepId === step.id}
        class:step--current-run={anyDeps && isReady && step.run_status === 'running'}
        onpointerenter={() => (hoveredStepId = step.id)}
        onpointerleave={() => {
          if (hoveredStepId === step.id) hoveredStepId = null
        }}
        oncontextmenu={(e) => onStepContextMenu?.(e, step)}
      >
        <span
          class="step__mark"
          title={blocked ? blockHint : isFailed ? 'Провален' : isSkipped ? 'Пропущен' : undefined}
        >
          <Icon
            name={isDone
              ? 'check'
              : isFailed
                ? 'close'
                : isSkipped
                  ? 'subtract'
                  : blocked
                    ? 'lock'
                    : step.run_status === 'running'
                      ? 'play'
                      : 'circle'}
            size={13}
          />
        </span>
        <span class="step__main">
          <span class="step__title"
            ><span class="strike" class:strike--done={isDone || isSkipped}
              ><RefText source={step.title} {labels} {onRef} /></span
            ></span
          >
          {#if step.check_command || step.script_id}
            <StepAutoChip {step} waiting={blocked} last={stepRuns[String(step.id)]} />
          {/if}
          {#if blocked && blockNames.length}
            <span class="step__dep-hint" title={blockHint}>← {blockNames.join(', ')}</span>
          {:else if complexDag && step.depends_on_ids?.length}
            <span class="step__dep-hint">
              ← {step.depends_on_ids.map((id: number) => stepById.get(id)?.title || `#${id}`).join(', ')}
            </span>
          {/if}
          {#if isFailed}
            <div class="step__fail-bar">
              {#if step.fail_reason}
                <span class="step__fail-reason">{step.fail_reason}</span>
              {/if}
              <span class="step__fail-actions">
                <button
                  type="button"
                  class="btn btn--ghost btn--xs"
                  disabled={stepActionBusyId != null}
                  onclick={() => onRetryStep(quest.id, step.id)}
                >
                  Повторить
                </button>
                <button
                  type="button"
                  class="btn btn--ghost btn--xs"
                  disabled={stepActionBusyId != null}
                  onclick={() => onSkipStep(quest.id, step.id)}
                >
                  Пропустить
                </button>
              </span>
            </div>
          {:else if isSkipped}
            {@const lockedByChild = hasLockedDependents(quest.steps, step.id)}
            <span class="step__skipped-bar">
              <span class="step__skipped-tag">пропущен</span>
              <button
                type="button"
                class="btn btn--ghost btn--icon step__unskip"
                disabled={stepActionBusyId != null || lockedByChild}
                aria-label={lockedByChild ? 'Нельзя вернуть: зависимые шаги уже запущены или выполнены' : 'Вернуть шаг в ожидание'}
                title={lockedByChild ? 'Нельзя вернуть: зависимые шаги уже запущены или выполнены' : 'Вернуть шаг в ожидание'}
                onclick={() => onRetryStep(quest.id, step.id)}
              >
                <Icon name="renew" size={12} />
              </button>
            </span>
          {/if}
        </span>
        <div class="step__controls">
          {#if step.progress_current > 0 && !isFailed}
            <button
              type="button"
              class="step__btn"
              aria-label="Уменьшить прогресс"
              disabled={stepBusyId != null}
              onclick={() => onBumpStep(step, -1, quest.id)}
            >
              <Icon name="subtract" size={14} />
            </button>
          {:else}
            <span class="step__btn-slot" aria-hidden="true"></span>
          {/if}
          {#if stepEditId === step.id}
            <input
              class="step__progress-input"
              type="number"
              min="0"
              max={step.progress_total}
              step="1"
              value={stepEditValue}
              disabled={stepBusyId != null || blocked}
              aria-label="Прогресс шага"
              autofocus
              oninput={(e) => onStepEditInput(e.currentTarget.value)}
              onkeydown={(e) => onStepEditKeydown(e, step)}
              onblur={() => onStepEditBlur(step)}
              onfocus={(e) => e.currentTarget.select()}
            />
            <span class="step__progress-total">/{step.progress_total}</span>
          {:else}
            <button
              type="button"
              class="step__progress"
              title={blocked ? blockHint : 'Двойной клик — задать значение'}
              disabled={stepBusyId != null || blocked || isFailed || isSkipped}
              ondblclick={() => !blocked && onBeginEditStep(step, quest.id)}
            >
              {step.progress_current}/{step.progress_total}
            </button>
          {/if}
          {#if step.progress_current < step.progress_total && !isSkipped && !isFailed}
            <button
              type="button"
              class="step__btn"
              aria-label={blocked ? blockHint : 'Увеличить прогресс'}
              title={blocked ? blockHint : undefined}
              disabled={stepBusyId != null || blocked}
              onclick={() => !blocked && onBumpStep(step, 1, quest.id)}
            >
              <Icon name="add" size={14} />
            </button>
          {:else}
            <span class="step__btn-slot" aria-hidden="true"></span>
          {/if}
        </div>
        <StepValues
          stepId={step.id}
          source={stepDesc}
          saved={step.description || ''}
          class="step__desc"
          {labels}
          {questlines}
          {onRef}
          typing={typingSteps.has(step.id)}
          onCommit={(text) => commitStepDescription(quest.id, step.id, text, quest.steps || [])}
        />
      </li>
    {/each}
  </ol>
{/if}
