<script lang="ts">
  import { untrack } from 'svelte'
  import DateInput from '@/shared/ui/DateInput.svelte'
  import TimeSelect from '@/shared/ui/TimeSelect.svelte'
  import { eventRangeError } from '../model/eventBounds.ts'

  let {
    active = true,
    allDay = $bindable(true),
    startDate = $bindable(''),
    startHour = $bindable('12'),
    startMinute = $bindable('00'),
    endDate = $bindable(''),
    endHour = $bindable('13'),
    endMinute = $bindable('00'),
    rangeError = $bindable(''),
  }: {
    active?: boolean
    allDay: boolean
    startDate: string
    startHour: string
    startMinute: string
    endDate: string
    endHour: string
    endMinute: string
    rangeError?: string
  } = $props()

  // Auto-advance endDate when startDate moves past endDate (or endDate is empty).
  $effect(() => {
    const isOpen = active
    const s = startDate
    if (!isOpen || !s) return
    untrack(() => {
      if (!endDate || endDate < s) {
        endDate = s
      }
    })
  })

  $effect(() => {
    rangeError = eventRangeError(allDay, startDate, startHour, startMinute, endDate, endHour, endMinute)
  })
</script>

<label class="check">
  <input type="checkbox" bind:checked={allDay} />
  Весь день
</label>
<div class="field-row">
  <div class="field">
    <span class="label">Начало</span>
    <div class="event-when">
      <DateInput bind:value={startDate} label="Начало" />
      {#if !allDay}
        <TimeSelect bind:hour={startHour} bind:minute={startMinute} label="Время начала" />
      {/if}
    </div>
  </div>
  <div class="field">
    <span class="label">Конец</span>
    <div class="event-when">
      <DateInput bind:value={endDate} label="Конец" />
      {#if !allDay}
        <TimeSelect bind:hour={endHour} bind:minute={endMinute} label="Время конца" />
      {/if}
    </div>
  </div>
</div>
{#if rangeError}
  <p class="form-error" role="alert">{rangeError}</p>
{/if}

<style>
  .event-when {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .event-when :global(.date-input) {
    flex: 1 1 auto;
    min-width: 0;
  }

  .event-when :global(.date-input__btn) {
    width: 100%;
    text-align: start;
  }
</style>
