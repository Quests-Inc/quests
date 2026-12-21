<script lang="ts">
  import { QUESTLINE_COLORS, QUESTLINE_ICONS } from '@/shared/api/client.ts'
  import Icon from '@/shared/ui/Icon.svelte'
  import EntityIcon from '@/shared/ui/EntityIcon.svelte'

  /**
   * Colour swatches + built-in icon grid + "upload your own" — the one
   * appearance picker, shared by the questline, note, event and workspace
   * modals (and the settings form). The upload itself happens on the
   * parent's save: it reads `pendingFile` (upload it) and `clearCustom`
   * (drop the current custom icon).
   */
  let {
    color = $bindable('#9a9a9a'),
    icon = $bindable('document'),
    iconUrl = null,
    pendingFile = $bindable(null),
    clearCustom = $bindable(false),
    ownerLabel = 'этого элемента',
    allowUpload = true,
    sectionLabels = false,
    icons = QUESTLINE_ICONS,
  }: {
    color?: string,
    icon?: string,
    iconUrl?: string | null,
    pendingFile?: File | null,
    clearCustom?: boolean,
    ownerLabel?: string,
    allowUpload?: boolean,
    sectionLabels?: boolean,
    icons?: string[],
  } = $props()

  let fileInput = $state((null as HTMLInputElement | null))
  let pendingPreview = $state((null as string | null))

  // Object URL for the picked file, revoked when it changes or goes away.
  $effect(() => {
    if (!pendingFile) {
      pendingPreview = null
      return
    }
    const url = URL.createObjectURL(pendingFile)
    pendingPreview = url
    return () => URL.revokeObjectURL(url)
  })

  let previewUrl = $derived(pendingPreview || (!clearCustom ? iconUrl : null))

  // Native <input type="color"> requires a strict #rrggbb value.
  let nativeColor = $derived(/^#[0-9a-fA-F]{6}$/.test(color) ? color : '#9a9a9a')

  function pickBuiltin(name: string) {
    icon = name
    clearCustom = true
    pendingFile = null
  }

  function onFileChange(event: { currentTarget: HTMLInputElement }) {
    const input = (event.currentTarget as HTMLInputElement)
    const file = input.files?.[0] || null
    input.value = ''
    if (!file) return
    pendingFile = file
    clearCustom = false
  }

  function removeCustom() {
    pendingFile = null
    clearCustom = true
  }
</script>

<div class="field">
  {#if sectionLabels}<h5 class="cip__section-label">Цвет</h5>{:else}<span class="label">Цвет</span>{/if}
  <div class="cip__row">
    <div class="cip__swatches" role="radiogroup" aria-label="Цвет">
      {#each QUESTLINE_COLORS as c}
        <button
          type="button"
          class="cip__swatch"
          class:cip__swatch--on={color === c}
          style="--swatch: {c}"
          role="radio"
          aria-checked={color === c}
          aria-label={c}
          onclick={() => (color = c)}
        ></button>
      {/each}
    </div>
    <div class="cip__hex-wrap">
      <input
        class="cip__color-native"
        type="color"
        value={nativeColor}
        aria-label="Выбрать произвольный цвет"
        title="Выбрать произвольный цвет"
        oninput={(e) => (color = (e.currentTarget as HTMLInputElement).value)}
      />
      <input class="mono cip__hex" type="text" bind:value={color} maxlength="16" aria-label="Цвет, hex" />
    </div>
  </div>
</div>

<div class="field">
  {#if sectionLabels}<h5 class="cip__section-label">Иконка</h5>{:else}<span class="label">Иконка</span>{/if}
  <div class="cip__row">
    <div class="cip__icons" role="radiogroup" aria-label="Иконка">
      {#each icons as name}
        <button
          type="button"
          class="cip__icon"
          class:cip__icon--on={!previewUrl && icon === name}
          style="--line-color: {color}"
          role="radio"
          aria-checked={!previewUrl && icon === name}
          aria-label={name}
          title={name}
          onclick={() => pickBuiltin(name)}
        >
          <Icon {name} size={16} />
        </button>
      {/each}
      {#if allowUpload}
        {#if previewUrl}
          <div class="cip__custom-slot">
            <button
              type="button"
              class="cip__icon cip__icon--on cip__icon--custom"
              style="--line-color: {color}"
              title="Заменить свою иконку ({ownerLabel})"
              aria-label="Заменить свою иконку"
              onclick={() => fileInput?.click()}
            >
              <EntityIcon iconUrl={previewUrl} size="sm" />
            </button>
            <button
              type="button"
              class="cip__custom-rm"
              title="Убрать свою иконку"
              aria-label="Убрать свою иконку"
              onclick={removeCustom}
            >
              <Icon name="close" size={9} />
            </button>
          </div>
        {:else}
          <button
            type="button"
            class="cip__icon cip__icon--upload"
            title="Загрузить свою иконку (только для {ownerLabel})"
            aria-label="Загрузить свою иконку"
            onclick={() => fileInput?.click()}
          >
            <Icon name="add" size={16} />
          </button>
        {/if}
        <input
          bind:this={fileInput}
          class="cip__file"
          type="file"
          accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
          onchange={onFileChange}
        />
      {/if}
    </div>
  </div>
</div>

<style>
  .cip__section-label {
    margin: var(--space-2, 0.5rem) 0 0;
    font-size: 0.78rem;
    letter-spacing: 0.03em;
    text-transform: uppercase;
    color: var(--color-fg-muted, #9a9a9a);
  }

  .cip__row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.6rem;
  }

  .cip__swatches,
  .cip__icons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem;
  }

  .cip__swatch {
    width: 2rem;
    height: 2rem;
    padding: 0;
    border: 1px solid rgba(255, 255, 255, 0.08);
    border-radius: var(--radius-sm, 4px);
    background: var(--swatch);
    cursor: pointer;
    box-sizing: border-box;
  }

  .cip__swatch:hover {
    filter: brightness(1.08);
  }

  .cip__swatch--on {
    border-color: var(--color-fg, #e8e8e8);
    box-shadow: inset 0 0 0 2px var(--color-bg-raised, #1a1a1a);
  }

  .cip__hex-wrap {
    display: inline-flex;
    align-items: center;
    height: 2rem;
    box-sizing: border-box;
    padding: 0 0.45rem 0 0.25rem;
    gap: 0.4rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 4px);
    background: var(--color-bg, #121212);
  }

  .cip__hex-wrap:focus-within {
    border-color: var(--color-accent, #c9a227);
  }

  .cip__color-native {
    width: 1.4rem;
    height: 1.4rem;
    padding: 0;
    border: 0;
    border-radius: 3px;
    background: transparent;
    cursor: pointer;
    flex-shrink: 0;
  }

  .cip__color-native::-webkit-color-swatch-wrapper {
    padding: 0;
  }

  .cip__color-native::-webkit-color-swatch {
    border: 1px solid rgba(255, 255, 255, 0.14);
    border-radius: 3px;
  }

  .cip__color-native::-moz-color-swatch {
    border: 1px solid rgba(255, 255, 255, 0.14);
    border-radius: 3px;
  }

  .cip__row .cip__hex {
    width: 5.5rem;
    height: 100%;
    padding: 0 !important;
    border: 0 !important;
    background: transparent !important;
    box-shadow: none !important;
    font-size: 0.85rem;
    outline: none;
  }

  .cip__icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2rem;
    height: 2rem;
    padding: 0;
    box-sizing: border-box;
    overflow: hidden;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 4px);
    background: var(--color-bg-muted, #242424);
    color: var(--color-fg-muted, #9a9a9a);
    cursor: pointer;
  }

  .cip__icon:hover:not(.cip__icon--on) {
    color: var(--color-fg, #e8e8e8);
    border-color: var(--color-border-strong, #4a4a4a);
  }

  .cip__icon--on {
    border-color: var(--line-color, var(--color-accent, #c9a227));
    color: var(--line-color, var(--color-accent, #c9a227));
    background: color-mix(in srgb, var(--line-color, var(--color-accent, #c9a227)) 16%, transparent);
  }

  .cip__icon--upload {
    border-style: dashed;
    background: transparent;
    color: var(--color-fg-subtle, #7a7a7a);
  }

  .cip__icon--upload:hover {
    color: var(--color-accent, #c9a227);
    border-color: var(--color-accent, #c9a227);
    background: color-mix(in srgb, var(--color-accent, #c9a227) 8%, transparent);
  }

  .cip__custom-slot {
    position: relative;
    display: inline-flex;
  }

  .cip__icon--custom {
    color: var(--line-color, currentColor);
  }

  .cip__icon--custom :global(.ql-icon--custom) {
    width: 1.15rem;
    height: 1.15rem;
  }

  .cip__custom-rm {
    position: absolute;
    top: -0.35rem;
    right: -0.35rem;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 0.95rem;
    height: 0.95rem;
    padding: 0;
    border: 1px solid var(--color-border-strong, #4a4a4a);
    border-radius: 50%;
    background: var(--color-bg-raised, #1a1a1a);
    color: var(--color-fg-muted, #9a9a9a);
    cursor: pointer;
  }

  .cip__custom-rm:hover {
    border-color: var(--color-danger, #b54a3a);
    color: var(--color-danger, #b54a3a);
  }

  .cip__file {
    position: absolute;
    width: 1px;
    height: 1px;
    opacity: 0;
    pointer-events: none;
  }
</style>
