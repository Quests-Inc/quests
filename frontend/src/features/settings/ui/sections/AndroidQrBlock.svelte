<script lang="ts">
  import SettingsBlock from './SettingsBlock.svelte'
  import { currentWorkspaceName } from '../../model/workspaceState.svelte.ts'

  let { username = '' }: { username?: string } = $props()

  let qrDataUrl = $state('')
  let pairUri = $state('')
  let busy = $state(false)
  let error = $state('')
  let copied = $state(false)

  async function buildQr() {
    busy = true
    error = ''
    try {
      const url = new URL('quests://pair')
      url.searchParams.set('url', location.origin)
      if (username) url.searchParams.set('user', username)
      const ws = currentWorkspaceName()
      if (ws) url.searchParams.set('ws', ws)
      pairUri = url.toString()

      const { default: QRCode } = await import('qrcode')
      qrDataUrl = await QRCode.toDataURL(pairUri, {
        margin: 2,
        width: 220,
        errorCorrectionLevel: 'M',
      })
    } catch (e) {
      error = e instanceof Error ? e.message : 'не удалось сгенерировать QR'
    } finally {
      busy = false
    }
  }

  function hideQr() {
    qrDataUrl = ''
    pairUri = ''
    error = ''
  }

  async function copyUri() {
    if (!pairUri) return
    try {
      await navigator.clipboard.writeText(pairUri)
      copied = true
      setTimeout(() => (copied = false), 1800)
    } catch {
      /* selectable fallback */
    }
  }
</script>

<SettingsBlock
  title="Подключить телефон (QR)"
  hint="QR передаёт только адрес сервера, имя пользователя и текущее пространство — без токена и сессии. После сканирования потребуется подтвердить вход на телефоне."
>
  {#if !qrDataUrl}
    <div class="qr__actions">
      <button type="button" class="btn btn--accent" disabled={busy} onclick={buildQr}>
        {busy ? 'Генерируем…' : 'Показать QR для Android'}
      </button>
    </div>
  {:else}
    <div class="qr__panel">
      <div class="qr__frame">
        <img src={qrDataUrl} alt="QR-код для подключения Android-приложения" width="220" height="220" />
      </div>
      <div class="qr__meta">
        <div><span class="qr__label">Сервер:</span> <span class="mono">{location.origin}</span></div>
        {#if username}<div><span class="qr__label">Пользователь:</span> <span class="mono">{username}</span></div>{/if}
        {#if currentWorkspaceName()}<div><span class="qr__label">Пространство:</span> {currentWorkspaceName()}</div>{/if}
        <div class="qr__buttons">
          <button type="button" class="btn btn--ghost" onclick={copyUri}>{copied ? 'Скопировано' : 'Копировать ссылку'}</button>
          <button type="button" class="btn btn--ghost" onclick={hideQr}>Скрыть</button>
        </div>
      </div>
    </div>
  {/if}
  {#if error}<p class="err" role="alert">{error}</p>{/if}
</SettingsBlock>

<style>
  .qr__actions {
    display: flex;
    gap: 0.5rem;
  }
  .qr__panel {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 1rem;
  }
  .qr__frame {
    flex: 0 0 auto;
    padding: 0.5rem;
    border-radius: var(--radius-md, 8px);
    background: #ffffff;
    line-height: 0;
  }
  .qr__frame img {
    display: block;
    width: 11.5rem;
    height: 11.5rem;
  }
  .qr__meta {
    display: grid;
    gap: 0.4rem;
    min-width: 0;
    font-size: var(--text-sm, 0.875rem);
    color: var(--color-fg);
  }
  .qr__label {
    color: var(--color-fg-muted);
  }
  .qr__buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-top: 0.35rem;
  }
  .mono {
    font-family: var(--font-mono, monospace);
    font-size: 0.8em;
    word-break: break-all;
  }
  .err {
    margin: 0.4rem 0 0;
    font-size: var(--text-xs, 0.75rem);
    color: var(--color-danger, #b54a3a);
  }
</style>
