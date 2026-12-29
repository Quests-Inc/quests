<script lang="ts">
  import SettingsBlock from './SettingsBlock.svelte'
  import { sttSettings } from '@/shared/model/sttSettings.svelte.ts'
  import { localModels } from '@/shared/model/localModels.svelte.ts'
  import { checkStt } from '@/shared/api/stt.ts'

  let { health, liveStatus = 'off' }: { health: { api: string, overlay: string, telegram: string, webdav?: string, detail?: any }, liveStatus?: string } = $props()

  function statusLabel(s: string) {
    if (s === 'ok' || s === 'live') return 'онлайн'
    if (s === 'offline' || s === 'off') return 'офлайн'
    if (s === 'disabled') return 'не настроен'
    if (s === 'warn') return 'опережает'
    if (s === 'connecting' || s === 'reconnect') return 'переподключение'
    return 'неизвестно'
  }

  $effect(() => {
    void localModels.load()
  })

  let checking = $state(false)
  let verdict = $state<{ ok: boolean; text: string } | null>(null)

  async function check() {
    checking = true
    verdict = null
    try {
      verdict = { ok: true, text: await checkStt() }
    } catch (e) {
      verdict = { ok: false, text: e instanceof Error ? e.message : String(e) }
    } finally {
      checking = false
    }
  }

  function ageLabel(comp: string) {
    const row = health?.detail?.components?.[comp]
    if (comp === 'db') {
      return row?.detail || ''
    }
    if (row?.status === 'warn') {
      // The probe's own explanation (e.g. StreamMaxLength below the upload limit) beats an age.
      return row?.detail || 'нет опроса'
    }
    if (row?.status === 'disabled') {
      if (comp === 'clamav') return 'нет адреса'
      if (comp === 'backup') return 'выключен или ещё не было'
      return 'нет URL'
    }
    const age = row?.age_seconds
    if (age == null) {
      return comp === 'webdav' || comp === 'clamav' || comp === 'backup' ? 'нет опроса' : 'нет сигнала активности'
    }
    if (age < 2) return 'только что'
    return `${age} с назад`
  }

  function probeStatus(comp: string) {
    return health?.detail?.components?.[comp]?.status || (health as Record<string, any>)[comp] || 'unknown'
  }

  function chipOf(s: string) {
    if (s === 'ok' || s === 'offline' || s === 'warn') return s
    return 'unknown'
  }

  // «опережает» is the db's warn (schema ahead of the binary); the clamav one is a different story.
  function rowLabel(comp: string, s: string) {
    if (comp === 'clamav' && s === 'warn') return 'лимит clamd'
    return statusLabel(s)
  }

  const rows = $derived([
    { name: 'API', status: health.api, label: statusLabel(health.api), meta: `HTTP · WS ${statusLabel(liveStatus)}` },
    { name: 'БД', status: chipOf(probeStatus('db')), label: statusLabel(probeStatus('db')), meta: ageLabel('db') },
    { name: 'HUD', status: health.overlay, label: statusLabel(health.overlay), meta: ageLabel('overlay') },
    { name: 'Telegram', status: health.telegram, label: statusLabel(health.telegram), meta: ageLabel('telegram') },
    { name: 'WebDAV', status: chipOf(probeStatus('webdav')), label: statusLabel(probeStatus('webdav')), meta: ageLabel('webdav') },
    { name: 'ClamAV', status: chipOf(probeStatus('clamav')), label: rowLabel('clamav', probeStatus('clamav')), meta: ageLabel('clamav') },
    { name: 'Бэкап', status: chipOf(probeStatus('backup')), label: statusLabel(probeStatus('backup')), meta: ageLabel('backup') },
  ])
</script>

<SettingsBlock
  title="Сервисы"
  hint="API отвечает сам; HUD и бот шлют сигналы активности. WebDAV и ClamAV сервер опрашивает сам раз в 15 с. БД — сверка версии схемы при старте."
>
  <ul class="svc-list">
    {#each rows as r (r.name)}
      <li class="svc" data-status={r.status}>
        <span class="svc__dot" aria-hidden="true"></span>
        <span class="svc__name">{r.name}</span>
        <span class="svc__status">{r.label}</span>
        <span class="svc__meta">{r.meta}</span>
      </li>
    {/each}
  </ul>
</SettingsBlock>

<SettingsBlock title="Распознавание речи" hint="Настраивается администратором сервера через переменные QUESTS_STT_* или CLI quests-server stt (ADR-0007). Правый клик по плееру в заметке — «Распознать», черновик ляжет под плеер.">
  <ul class="svc-list">
    <li class="svc" data-status={sttSettings.enabled ? 'ok' : 'unknown'}>
      <span class="svc__dot" aria-hidden="true"></span>
      <span class="svc__name">STT</span>
      <span class="svc__status">{sttSettings.enabled ? 'настроен' : 'не настроен'}</span>
      <span class="svc__meta">
        {#if sttSettings.enabled}
          модель: {sttSettings.model} · язык: {sttSettings.language === 'auto' ? 'авто' : sttSettings.language}{sttSettings.hasKey ? ' · с ключом' : ''}
        {:else}
          задайте QUESTS_STT_BASE или quests-server stt set --base …
        {/if}
      </span>
    </li>
  </ul>
  <div class="stt stt--row">
    <button type="button" class="btn btn--ghost" disabled={!sttSettings.enabled || checking} onclick={() => void check()}>
      {checking ? 'Проверяю…' : 'Проверить'}
    </button>
    <span class="stt__verdict" data-ok={verdict?.ok}>{verdict?.text}</span>
  </div>
</SettingsBlock>

<SettingsBlock title="Местные модели" hint="Выбираются администратором сервера через QUESTS_MODEL_* или quests-server models (ADR-0007). Если в папке одна модель, она используется автоматически.">
  <ul class="svc-list">
    {#each [
      { name: 'Пунктуация', selected: localModels.punct, installed: localModels.installed.punct },
      { name: 'Разбивка по строкам', selected: localModels.lines, installed: localModels.installed.lines },
      { name: 'Выделение', selected: localModels.emphasis, installed: localModels.installed.emphasis },
    ] as m (m.name)}
      {@const active = m.selected || (m.installed.length === 1 ? m.installed[0] : '')}
      <li class="svc" data-status={active ? 'ok' : 'unknown'}>
        <span class="svc__dot" aria-hidden="true"></span>
        <span class="svc__name">{m.name}</span>
        <span class="svc__status">{active ? 'активна' : 'запасная'}</span>
        <span class="svc__meta">
          {#if active}
            {active}{#if m.installed.length > 1} · доступно: {m.installed.join(', ')}{/if}
          {:else if m.installed.length > 0}
            доступно: {m.installed.join(', ')}
          {:else}
            в папке пусто — используется запасной вариант
          {/if}
        </span>
      </li>
    {/each}
  </ul>
  {#if localModels.error}<p class="stt__err">{localModels.error}</p>{/if}
</SettingsBlock>

<style>
  .svc-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.35rem;
  }
  .stt { display: grid; gap: 0.2rem; margin-top: 0.55rem; color: var(--color-fg-muted); font-size: 0.85rem; }
  .stt__in { width: 100%; box-sizing: border-box; }
  .stt--row { grid-auto-flow: column; justify-content: start; align-items: center; gap: 0.6rem; }
  .stt__verdict { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .stt__verdict[data-ok='true'] { color: var(--color-ok, #4caf6d); }
  .stt__verdict[data-ok='false'] { color: var(--color-danger, #d24a4a); }
  .stt__err { margin: 0.35rem 0 0; color: var(--color-danger, #d24a4a); font-size: 0.8rem; }
  .svc {
    display: grid;
    grid-template-columns: auto 1fr auto;
    grid-template-areas:
      "dot name status"
      "dot meta meta";
    column-gap: 0.55rem;
    row-gap: 0.1rem;
    align-items: center;
    padding: 0.55rem 0.7rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-lg, 12px);
    background: color-mix(in srgb, var(--color-bg, #121212) 70%, transparent);
  }
  .svc__dot {
    grid-area: dot;
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 50%;
    background: currentColor;
  }
  .svc__name {
    grid-area: name;
    font-weight: 600;
    font-size: var(--text-sm, 0.875rem);
  }
  .svc__status {
    grid-area: status;
    font-family: var(--font-mono, monospace);
    font-size: var(--text-xs, 0.75rem);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .svc__meta {
    grid-area: meta;
    font-size: var(--text-xs, 0.75rem);
    color: var(--color-fg-muted, #9a9a9a);
  }
  .svc[data-status='ok'] {
    color: var(--color-success, #7a9e3a);
  }
  .svc[data-status='offline'] {
    color: var(--color-danger, #b54a3a);
  }
  .svc[data-status='warn'] {
    color: var(--color-warning, #c47a20);
  }
  .svc[data-status='unknown'] {
    color: var(--color-fg-subtle, #6e6e6e);
  }
  .svc[data-status='unknown'] .svc__name {
    color: var(--color-fg, #e8e8e8);
  }
</style>
