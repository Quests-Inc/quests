<script lang="ts">
  import Icon from '@/shared/ui/Icon.svelte'

  let {
    value = $bindable(''),
    label = 'Пароль',
    name = 'password',
    autocomplete = 'current-password',
    placeholder = '',
    disabled = false,
    autofocus = false,
  }: {
    value?: string
    label?: string
    name?: string
    autocomplete?: 'current-password' | 'new-password'
    placeholder?: string
    disabled?: boolean
    autofocus?: boolean
  } = $props()

  let revealed = $state(false)
  let capsLock = $state(false)

  function onKey(e: KeyboardEvent) {
    capsLock = e.getModifierState?.('CapsLock') ?? false
  }
</script>

<label class="pw-label">
  <span>{label}</span>
  <span class="pw-wrap">
    <!-- svelte-ignore a11y_autofocus -->
    <input
      class="pw-input"
      type={revealed ? 'text' : 'password'}
      {name}
      {autocomplete}
      {placeholder}
      {disabled}
      {autofocus}
      bind:value
      onkeydown={onKey}
      onkeyup={onKey}
      onblur={() => (capsLock = false)}
    />
    <button
      type="button"
      class="pw-eye"
      {disabled}
      aria-label={revealed ? 'Скрыть пароль' : 'Показать пароль'}
      title={revealed ? 'Скрыть пароль' : 'Показать пароль'}
      onclick={() => (revealed = !revealed)}
    >
      <Icon name={revealed ? 'eye-off' : 'eye'} size={16} />
    </button>
  </span>
  {#if capsLock}
    <span class="pw-caps">Включён Caps Lock</span>
  {/if}
</label>

<style>
  .pw-label {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-family: var(--font-ui);
    font-size: 0.82rem;
    color: var(--color-fg-muted);
  }
  .pw-wrap {
    position: relative;
    display: flex;
    align-items: center;
  }
  .pw-input {
    width: 100%;
    box-sizing: border-box;
    padding: 9px 38px 9px 11px !important;
    font-family: var(--font-body);
    font-size: 0.95rem;
    color: var(--color-fg);
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
  }
  .pw-input:focus {
    outline: none;
    border-color: var(--color-accent);
  }
  .pw-eye {
    position: absolute;
    right: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    margin: 0;
    padding: 0;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--color-fg-muted);
    cursor: pointer;
  }
  .pw-eye:hover:not(:disabled) {
    color: var(--color-fg);
  }
  .pw-caps {
    font-size: 0.75rem;
    color: var(--color-warning, #d79921);
  }
</style>
