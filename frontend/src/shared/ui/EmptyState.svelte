<script lang="ts">
  import Icon from './Icon.svelte'

  /**
   * Единое пустое состояние: надпись + опциональные иконка, пояснение и действия.
   * Заменяет разнородные `.empty`, `.hint`, `notes__empty`, `repo-empty` и т.д.
   *
   * Варианты:
   *  - 'panel'  — большая пустая панель (master-detail «ничего не выбрано», пустая
   *               коллекция на всю ширину списка): по центру, крупнее.
   *  - 'inline' — узкие места: сайдбары, дропдауны, подгруппы: слева, мельче.
   *
   * Действия (кнопки «создать первый», «Сбросить фильтры») — через сниппет children.
   */
  let {
    title = '',
    hint = '',
    icon = '',
    variant = 'panel',
    center = false,
    heading = null,
    hintContent = null,
    children = null,
  }: {
    title?: string,
    hint?: string,
    icon?: string,
    variant?: 'panel' | 'inline',
    /** В inline-варианте — центрировать вместо выравнивания влево. */
    center?: boolean,
    /** Надпись со ссылкой внутри. Иначе показывается `title`. */
    heading?: import('svelte').Snippet | null,
    /** Пояснение со ссылкой внутри. Иначе показывается `hint`. */
    hintContent?: import('svelte').Snippet | null,
    children?: import('svelte').Snippet | null,
  } = $props()
</script>

<div class="es" class:es--panel={variant === 'panel'} class:es--inline={variant === 'inline'} class:es--center={center} role="status">
  {#if icon}<span class="es__icon"><Icon name={icon} size={variant === 'panel' ? 28 : 16} /></span>{/if}
  {#if heading || title}<p class="es__title">{#if heading}{@render heading()}{:else}{title}{/if}</p>{/if}
  {#if hintContent}<p class="es__hint">{@render hintContent()}</p>{:else if hint}<p class="es__hint">{hint}</p>{/if}
  {#if children}<div class="es__actions">{@render children()}</div>{/if}
</div>

<style>
  .es {
    color: var(--color-fg-muted, #9a9a9a);
    font-family: var(--font-ui, sans-serif);
  }

  .es__title,
  .es__hint {
    margin: 0;
  }

  /* Ссылка внутри надписи: то же слово, без кнопки на фоне панели. */
  .es :global(.es-link) {
    padding: 0;
    border: 0;
    background: none;
    color: var(--color-accent, #c9a227);
    font: inherit;
    letter-spacing: inherit;
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-underline-offset: 0.18em;
    cursor: pointer;
  }

  .es :global(.es-link:hover),
  .es :global(.es-link:focus-visible) {
    color: var(--color-fg, #e8e8e8);
  }

  .es :global(.es-link:focus-visible) {
    outline: 1px solid var(--color-accent, #c9a227);
    outline-offset: 2px;
  }

  .es__icon {
    color: var(--color-fg-subtle, #6e6e6e);
    line-height: 0;
  }

  .es__actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2, 0.5rem);
    justify-content: center;
  }

  /* Панель: по центру, на всю доступную высоту. Колонка не шире сетки
     карточек: иначе flex-wrap ставит узкую кнопку на одну линию с секцией
     и она наезжает на правый ряд. */
  .es--panel {
    min-height: 0;
    height: 100%;
    display: grid;
    grid-template-columns: min(46rem, 100%);
    align-content: center;
    justify-content: center;
    justify-items: center;
    gap: var(--space-3, 0.75rem);
    padding: var(--space-5, 1.5rem);
    text-align: center;
  }

  .es--panel .es__actions {
    flex-direction: column;
    align-items: center;
    width: 100%;
    min-width: 0;
  }

  .es--panel .es__title {
    font-size: var(--text-md, 1rem);
  }

  .es--panel .es__hint {
    max-width: 34rem;
    font-size: var(--text-sm, 0.875rem);
    color: var(--color-fg-subtle, #6e6e6e);
  }

  /* Инлайн: слева, компактно — для сайдбаров, дропдаунов, подгрупп. */
  .es--inline {
    display: grid;
    justify-items: start;
    gap: var(--space-2, 0.5rem);
    padding: var(--space-4, 1rem);
    text-align: left;
  }

  .es--inline .es__title {
    font-size: var(--text-sm, 0.875rem);
  }

  .es--inline .es__hint {
    font-size: var(--text-xs, 0.8rem);
    color: var(--color-fg-subtle, #6e6e6e);
  }

  .es--inline .es__actions {
    justify-content: start;
  }

  .es--inline.es--center {
    justify-items: center;
    text-align: center;
  }

  .es--inline.es--center .es__actions {
    justify-content: center;
  }
</style>
