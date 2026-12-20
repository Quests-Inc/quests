<script lang="ts">
  import type { Snippet } from 'svelte'
  let { onsubmit, children }: { onsubmit?: (e: SubmitEvent) => void; children: Snippet } = $props()
</script>

<div class="auth-shell">
  <form class="auth-card" {onsubmit}>
    <h1>Quests</h1>
    {@render children()}
  </form>
</div>

<style>
  .auth-shell {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: max(24px, env(safe-area-inset-top)) max(24px, env(safe-area-inset-right))
      max(24px, env(safe-area-inset-bottom)) max(24px, env(safe-area-inset-left));
    background: var(--color-bg);
  }

  .auth-card {
    width: min(360px, 100%);
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 28px;
    background: var(--color-bg-raised);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-lg);
  }

  h1 {
    margin: 0;
    font-family: var(--font-display);
    font-size: 1.6rem;
    color: var(--color-fg);
  }

  .auth-card :global(.hint) {
    margin: -6px 0 4px;
    font-family: var(--font-ui);
    font-size: 0.85rem;
    line-height: 1.4;
    color: var(--color-fg-muted);
  }

  .auth-card :global(label) {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-family: var(--font-ui);
    font-size: 0.82rem;
    color: var(--color-fg-muted);
  }

  .auth-card :global(input) {
    box-sizing: border-box;
    width: 100%;
    padding: 9px 11px;
    font-family: var(--font-body);
    font-size: 0.95rem;
    color: var(--color-fg);
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-sm);
  }

  .auth-card :global(input:focus) {
    outline: none;
    border-color: var(--color-accent);
  }

  .auth-card :global(input:autofill) {
    color: var(--color-fg);
    -webkit-text-fill-color: var(--color-fg);
    caret-color: var(--color-fg);
    box-shadow: inset 0 0 0 1000px var(--color-bg);
  }

  .auth-card :global(button[type='submit']),
  .auth-card :global(button.auth-primary) {
    margin-top: 4px;
    padding: 10px;
    font-family: var(--font-ui);
    font-size: 0.9rem;
    color: var(--color-accent-fg);
    background: var(--color-accent);
    border: none;
    border-radius: var(--radius-sm);
    cursor: pointer;
  }

  .auth-card :global(button.link) {
    margin-top: 0;
    padding: 4px;
    color: var(--color-fg-muted);
    background: transparent;
    border: none;
    font-family: var(--font-ui);
    font-size: 0.8rem;
    cursor: pointer;
  }

  .auth-card :global(button:disabled) {
    opacity: 0.55;
    cursor: default;
  }

  .auth-card :global(.error) {
    margin: 0;
    font-family: var(--font-ui);
    font-size: 0.82rem;
    color: var(--color-danger);
  }
</style>
