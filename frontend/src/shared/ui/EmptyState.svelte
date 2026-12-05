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
    title,
    hint = '',
    icon = '',
    variant = 'panel',
    center = false,
    children = null,
  }: {
    title: string,
    hint?: string,
    icon?: string,
    variant?: 'panel' | 'inline',
    /** В inline-варианте — центрировать вместо выравнивания влево. */
    center?: boolean,
    children?: import('svelte').Snippet | null,
  } = $props()
</script>

<div class="es" class:es--panel={variant === 'panel'} class:es--inline={variant === 'inline'} class:es--center={center} role="status">
  {#if icon}<span class="es__icon"><Icon name={icon} size={variant === 'panel' ? 28 : 16} /></span>{/if}
  <p class="es__title">{title}</p>
  {#if hint}<p class="es__hint">{hint}</p>{/if}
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

  /* Панель: по центру, на всю доступную высоту/ширину родителя. */
  .es--panel {
    min-height: 0;
    height: 100%;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: var(--space-3, 0.75rem);
    padding: var(--space-5, 1.5rem);
    text-align: center;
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
