<script lang="ts">
  import DurationInput from './DurationInput.svelte'
  import HelpTip from './HelpTip.svelte'
  import Picker from './Picker.svelte'

  export type DeadlineAction = 'none' | 'expire' | 'fail'

  const OPTIONS: { id: DeadlineAction; label: string }[] = [
    { id: 'none', label: 'ничего не делать' },
    { id: 'expire', label: 'помечать просроченным' },
    { id: 'fail', label: 'помечать проваленным' },
  ]

  let {
    hours = $bindable(''),
    minutes = $bindable(''),
    action = $bindable<DeadlineAction>('expire'),
    showWindow = true,
    label = 'После срока',
  }: {
    hours?: string
    minutes?: string
    action?: DeadlineAction
    showWindow?: boolean
    label?: string
  } = $props()
</script>

{#if showWindow}
  <div class="inline-line">
    <span>Окно срочности</span>
    <DurationInput bind:hours bind:minutes label="Окно срочности" />
    <HelpTip label="Как работает окно срочности">
      <p>За это время до срока квест становится срочным. Цвет таймера меняется по оставшейся доле окна.</p>
      <p>Пустое или нулевое окно — нейтральный таймер без напоминания о начале окна. Действие после срока настраивается отдельно.</p>
    </HelpTip>
  </div>
{/if}
<div class="inline-line">
  <span>{label}</span>
  <Picker
    options={OPTIONS}
    bind:value={action}
    {label}
    searchable={false}
    allowNone={false}
    showDot={false}
    inline
  />
</div>
<p class="explain">
  {#if action === 'none'}
    Срок служит ориентиром; после него квест остаётся активным.
  {:else if action === 'fail'}
    После срока незавершённый активный квест становится <span class="deadline-word deadline-word--failed">проваленным</span>.
  {:else}
    После срока незавершённый активный квест становится <span class="deadline-word deadline-word--expired">просроченным</span>.
  {/if}
</p>

<style>
  .deadline-word--expired {
    color: var(--color-status-expired, #c47a20);
  }
  .deadline-word--failed {
    color: var(--color-status-failed, #b54a3a);
  }
</style>
