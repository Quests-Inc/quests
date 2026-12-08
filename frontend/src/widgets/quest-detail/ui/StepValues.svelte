<script lang="ts">
  import { ValueTable } from '@/entities/value'
  import { InlineProse } from '@/features/inline-prose'

  let {
    stepId,
    source = '',
    saved = '',
    class: className = '',
    labels = {},
    questlines = [],
    onRef,
    typing = false,
    onCommit,
  }: {
    stepId: number
    /** Текст на экране (может допечатываться). */
    source?: string
    /** Сохранённое описание — его и правим. */
    saved?: string
    class?: string
    labels?: Record<string, string>
    questlines?: { id: number; title?: string; color?: string | null }[]
    onRef?: (kind: string, id: number) => void
    typing?: boolean
    onCommit: (text: string) => Promise<unknown> | unknown
  } = $props()

  let values = $state({} as Record<string, string>)
</script>

<div class="step__values">
  <ValueTable variant="hidden" owner={{ kind: 'step', id: stepId }} onEffective={(text) => (values = text)} />
</div>
<InlineProse
  class={className}
  source={saved}
  display={source}
  {labels}
  {onRef}
  {typing}
  {values}
  {questlines}
  host={{ kind: 'step', id: stepId }}
  {onCommit}
/>
