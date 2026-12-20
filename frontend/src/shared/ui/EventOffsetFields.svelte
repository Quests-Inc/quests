<script lang="ts">
  import type { Snippet } from 'svelte'
  import DurationInput from '@/shared/ui/DurationInput.svelte'
  import Picker from '@/shared/ui/Picker.svelte'

  let {
    dir = $bindable<'before' | 'after'>('before'),
    edge = $bindable<'start' | 'end'>('start'),
    hours = $bindable(''),
    minutes = $bindable(''),
    children,
  }: {
    dir: 'before' | 'after'
    edge: 'start' | 'end'
    hours: string
    minutes: string
    children?: Snippet
  } = $props()
</script>

<div class="inline-line deadline-phrase deadline-phrase--event">
  <Picker
    options={[{ id: 'before', label: 'За' }, { id: 'after', label: 'Через' }]}
    bind:value={dir}
    label="Когда"
    searchable={false}
    allowNone={false}
    showDot={false}
    inline
  />
  <DurationInput bind:hours bind:minutes label="Сдвиг" />
  <span>{dir === 'after' ? 'после' : 'до'}</span>
  <Picker
    options={[{ id: 'start', label: 'начала' }, { id: 'end', label: 'конца' }]}
    bind:value={edge}
    label="Край события"
    searchable={false}
    allowNone={false}
    showDot={false}
    inline
  />
  {@render children?.()}
</div>
