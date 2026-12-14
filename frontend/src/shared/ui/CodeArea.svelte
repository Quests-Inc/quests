<script lang="ts">
  import { highlightCode } from '@/shared/lib/codeHighlight.ts'

  /**
   * A code editor that shows what it edits: a transparent textarea over its own highlighted picture, so the highlighting
   * follows the caret with no delay (the picture scrolls under the typed text; the language must be one codeHighlight
   * knows). Readonly where the value is.
   */
  let {
    value = $bindable(''),
    language,
    onchange,
    rows = 10,
    ariaLabel = 'Код',
  }: {
    value?: string
    language: string
    onchange?: (e: Event) => void
    rows?: number
    ariaLabel?: string
  } = $props()

  let hl = $state<HTMLDivElement | null>(null)
  // A trailing newline keeps the picture as tall as the textarea: the caret on the last empty line has a background too.
  const html = $derived(highlightCode(value, language) + '\n')

  function scroll(e: Event) {
    const t = e.currentTarget as HTMLTextAreaElement
    if (hl) {
      hl.scrollTop = t.scrollTop
      hl.scrollLeft = t.scrollLeft
    }
  }
</script>

<div class="codearea">
  <div class="codearea__hl" bind:this={hl} aria-hidden="true"><pre><code>{@html html}</code></pre></div>
  <textarea
    {rows}
    aria-label={ariaLabel}
    spellcheck="false"
    wrap="off"
    bind:value
    {onchange}
    onscroll={scroll}
  ></textarea>
</div>

<style>
  /* The picture and the textarea must share exact metrics, or the highlighting slides out from under the caret. */
  .codearea {
    position: relative;
    font-family: var(--font-mono, monospace);
    font-size: var(--text-xs, 0.75rem);
    line-height: 1.4;
  }

  .codearea__hl {
    position: absolute;
    inset: 0;
    overflow: hidden;
    pointer-events: none;
  }

  .codearea__hl pre,
  .codearea textarea {
    margin: 0;
    padding: 0.5rem;
    font: inherit;
    line-height: 1.4;
    white-space: pre;
    tab-size: 2;
  }

  .codearea textarea {
    position: relative;
    display: block;
    width: 100%;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 4px);
    background: transparent;
    color: transparent;
    caret-color: var(--color-fg, #ddd);
    resize: vertical;
  }

  .codearea textarea:focus-visible {
    outline: 1px solid var(--color-accent, #c9a227);
    outline-offset: -1px;
  }

  .codearea textarea::selection {
    background: color-mix(in srgb, var(--color-accent, #c9a227) 45%, transparent);
  }
</style>
