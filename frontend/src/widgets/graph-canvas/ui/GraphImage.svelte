<script lang="ts">
  import { retainDecodedImage, type DecodedImage, type ImageLease } from '@/shared/lib/decodedImageCache.ts'
  import { scheduleImage } from '@/shared/lib/imageStart.ts'
  import { untrack } from 'svelte'
  import { imageLevel } from '../model/imageQuality.ts'

  let {
    id,
    pixels,
    revision,
    hold = false,
    cardKey = '',
  }: { id: number | string; pixels: number; revision?: number; hold?: boolean; cardKey?: string } = $props()
  let quality = $state(untrack(() => imageLevel(pixels)))
  let failed = $state(false)
  let src = $state('')
  let image = $state<DecodedImage | null>(null)
  let imageId = $state<number | string | null>(null)
  let canvas = $state<HTMLCanvasElement | null>(null)
  const bitmaps = typeof createImageBitmap === 'function'
  const wanted = $derived(imageLevel(pixels))
  const url = $derived(
    `/api/attachments/${id}/image?preview=1${revision ? `&revision=${revision}` : ''}${quality ? `&thumb=${quality}` : ''}`,
  )

  $effect(() => {
    const next = wanted
    if (hold) return
    const timer = setTimeout(() => {
      if (next === 0 || (quality !== 0 && next > quality)) {
        quality = next
        failed = false
      }
    }, 240)
    return () => clearTimeout(timer)
  })

  $effect(() => {
    const next = url
    if (imageId !== id) {
      image = null
      src = ''
      imageId = id
    }
    let active = true
    let lease: ImageLease | null = null
    const cancel = scheduleImage(() => {
      if (!bitmaps) {
        src = next
        return
      }
      lease = retainDecodedImage(next)
      void lease.promise
        .then((decoded) => {
          if (!active) return
          image = decoded
          failed = false
        })
        .catch(() => {
          if (active) failed = true
        })
    }, cardKey)
    return () => {
      active = false
      cancel()
      lease?.release()
    }
  })

  $effect(() => {
    const decoded = image
    const target = canvas
    if (!decoded || !target) return
    if (target.width !== decoded.width) target.width = decoded.width
    if (target.height !== decoded.height) target.height = decoded.height
    const context = target.getContext('2d')
    context?.clearRect(0, 0, target.width, target.height)
    context?.drawImage(decoded.bitmap, 0, 0)
  })
</script>

{#if failed}
  <button type="button" class="image-fallback" onpointerdown={(e) => e.stopPropagation()} onclick={() => { quality = 0; failed = false }}>Загрузить оригинал</button>
{:else if bitmaps}
  {#if image}<canvas bind:this={canvas} aria-hidden="true"></canvas>{/if}
{:else if src}
  <img src={src} alt="" decoding="async" draggable="false" onerror={() => (failed = true)} />
{/if}

<style>
  img,
  canvas {
    display: block;
    width: 100%;
    height: 100%;
    min-height: 0;
    object-fit: contain;
    pointer-events: none;
  }
  .image-fallback {
    font-size: 12px;
    background: transparent;
    color: inherit;
    border: 0;
    padding: 4px;
    cursor: pointer;
  }
</style>
