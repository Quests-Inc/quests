<script lang="ts">
  import EntityIcon from './EntityIcon.svelte'

  /**
   * Ряд карточек «последние/частые» для пустых состояний: то, что показывается
   * вместо «Выберите X», чтобы рабочий элемент открывался в один клик.
   * Один компонент на все вкладки — заметки, журнал, скрипты, хуки, шаблоны.
   *
   * `meta` — вторая строка мелким («обновлена 2 ч назад», «дедлайн завтра»).
   * `color` красит иконку так же, как строки списков (через --line-color).
   */
  let {
    items,
    onSelect,
    label = '',
  }: {
    items: {
      id: string | number,
      title: string,
      icon?: string | null,
      iconUrl?: string | null,
      color?: string | null,
      meta?: string,
    }[],
    onSelect: (id: string | number) => void,
    label?: string,
  } = $props()
</script>

<section class="qc" aria-label={label || 'Быстрый доступ'}>
  {#if label}<p class="qc__label">{label}</p>{/if}
  <div class="qc__grid">
    {#each items as it (it.id)}
      <button type="button" class="qc__card" style:--line-color={it.color || undefined} onclick={() => onSelect(it.id)}>
        <span class="qc__icon"><EntityIcon icon={it.icon || 'document'} iconUrl={it.iconUrl ?? null} size="sm" /></span>
        <span class="qc__body">
          <span class="qc__title">{it.title}</span>
          {#if it.meta}<span class="qc__meta">{it.meta}</span>{/if}
        </span>
      </button>
    {/each}
  </div>
</section>

<style>
  .qc {
    display: grid;
    gap: var(--space-2, 0.5rem);
    max-width: 46rem;
    width: 100%;
    min-width: 0;
  }

  .qc__label {
    margin: 0;
    font-family: var(--font-ui, sans-serif);
    font-size: var(--text-xs, 0.75rem);
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--color-fg-subtle, #6e6e6e);
  }

  .qc__grid {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: var(--space-2, 0.5rem);
  }

  .qc__card {
    display: flex;
    align-items: flex-start;
    gap: var(--space-2, 0.5rem);
    flex: 0 1 14.5rem;
    width: min(100%, 14.5rem);
    padding: var(--space-2, 0.5rem) var(--space-3, 0.75rem);
    background: var(--color-bg-raised, #1a1a1a);
    border: 1px solid var(--color-border, #333333);
    border-radius: var(--radius-md, 4px);
    color: var(--color-fg, #e8e8e8);
    font-family: var(--font-ui, sans-serif);
    text-align: left;
    cursor: pointer;
    min-width: 0;
  }

  .qc__card:hover {
    background: var(--color-bg-hover, #2a2a2a);
    border-color: var(--color-border-strong, #4a4a4a);
  }

  .qc__icon {
    color: var(--line-color, var(--color-fg-muted, #9a9a9a));
    padding-top: 2px;
  }

  .qc__body {
    display: grid;
    gap: 2px;
    min-width: 0;
  }

  .qc__title {
    font-size: var(--text-sm, 0.875rem);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .qc__meta {
    font-size: var(--text-xs, 0.75rem);
    color: var(--color-fg-subtle, #6e6e6e);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
