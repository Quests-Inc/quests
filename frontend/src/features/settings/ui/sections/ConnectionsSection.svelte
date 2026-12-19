<script lang="ts">
  import { onMount } from 'svelte'
  import SettingsBlock from './SettingsBlock.svelte'
  import AndroidQrBlock from './AndroidQrBlock.svelte'
  import EmptyState from '@/shared/ui/EmptyState.svelte'
  import { fetchTokens, createToken, revokeToken, revokeExpiredTokens } from '@/shared/api/client.ts'
  import { currentWorkspaceName } from '../../model/workspaceState.svelte.ts'

  let { username = '' }: { username?: string } = $props()

  type TokenRow = {
    id: number
    name: string
    kind?: string
    description?: string
    device_id?: string | null
    expires_at?: string | null
    expired?: boolean
    created_at: string
    last_used_at: string | null
  }

  let tokens = $state<TokenRow[]>([])
  let name = $state('')
  let kind = $state('')
  let description = $state('')
  let ttlDays = $state(90)
  let busy = $state(false)
  let error = $state('')
  /** The freshly minted secret: shown once, then gone. */
  let fresh = $state<{ name: string; token: string; expires_at?: string | null } | null>(null)
  let copied = $state('')

  const PRESETS = [
    { kind: 'overlay', label: 'HUD' },
    { kind: 'mcp', label: 'MCP' },
    { kind: 'android', label: 'Android' },
    { kind: 'git', label: 'Git' },
    { kind: 'cli', label: 'CLI' },
    { kind: 'bot', label: 'Бот' },
  ] as const

  const TTL_OPTIONS = [
    { value: 30, label: '30 дней' },
    { value: 90, label: '90 дней' },
    { value: 365, label: '1 год' },
    { value: 0, label: 'Бессрочно' },
  ] as const

  const expiredCount = $derived(tokens.filter((t) => t.expired).length)

  async function load() {
    try {
      tokens = (await fetchTokens())?.tokens ?? []
    } catch (e) {
      error = e instanceof Error ? e.message : 'не удалось загрузить токены'
    }
  }
  onMount(load)

  async function create() {
    const n = name.trim()
    if (!n || busy) return
    busy = true
    error = ''
    try {
      const r = await createToken(n, {
        kind: kind || undefined,
        description: description.trim() || undefined,
        ttl_days: ttlDays,
      })
      fresh = { name: r.name, token: r.token, expires_at: r.expires_at }
      name = ''
      description = ''
      kind = ''
      ttlDays = 90
      await load()
    } catch (e) {
      error = e instanceof Error ? e.message : 'не удалось создать токен'
    } finally {
      busy = false
    }
  }

  async function revoke(t: { name: string; id: number }) {
    if (!confirm(`Отозвать токен «${t.name}»? Клиент с ним перестанет работать.`)) return
    error = ''
    try {
      await revokeToken(t.id)
      tokens = tokens.filter((x) => x.id !== t.id)
    } catch (e) {
      error = e instanceof Error ? e.message : 'не удалось отозвать'
    }
  }

  async function cleanupExpired() {
    error = ''
    try {
      await revokeExpiredTokens()
      await load()
    } catch (e) {
      error = e instanceof Error ? e.message : 'не удалось очистить просроченные'
    }
  }

  async function copy(text: string, key: string) {
    try {
      await navigator.clipboard.writeText(text)
      copied = key
      setTimeout(() => (copied = ''), 1800)
    } catch {
      /* the field is selectable — copy by hand */
    }
  }

  function when(iso: string | null | undefined) {
    if (!iso) return 'ни разу'
    const d = new Date(iso.endsWith('Z') ? iso : iso.replace(' ', 'T') + 'Z')
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('ru-RU', { dateStyle: 'short', timeStyle: 'short' })
  }

  function pickPreset(p: { kind: string; label: string }) {
    kind = p.kind
    if (!name.trim()) name = p.label
  }

  const envSnippet = $derived(fresh ? `QUESTS_API=${location.origin}\nQUESTS_API_TOKEN=${fresh.token}` : '')
</script>

<AndroidQrBlock {username} />

<SettingsBlock
  title="Новый токен"
  hint={`По умолчанию создаётся временный токен (90 дней). На /api/* пространство «${currentWorkspaceName() || '…'}» используется как дефолтное; на /git/* — строгая привязка.`}
>
  <form
    class="form"
    onsubmit={(e) => {
      e.preventDefault()
      create()
    }}
  >
    <div class="row">
      <input type="text" class="grow" placeholder="Например: HUD на ноутбуке" maxlength="64" bind:value={name} disabled={busy} />
      <select class="ttl" bind:value={ttlDays} disabled={busy} aria-label="Срок действия">
        {#each TTL_OPTIONS as opt (opt.value)}
          <option value={opt.value}>{opt.label}</option>
        {/each}
      </select>
      <button type="submit" class="btn btn--accent" disabled={busy || !name.trim()}>Создать</button>
    </div>
    <input type="text" placeholder="Описание (необязательно): устройство, назначение…" maxlength="200" bind:value={description} disabled={busy} />
  </form>
  <div class="presets">
    {#each PRESETS as p (p.kind)}
      <button type="button" class="btn btn--ghost preset" class:preset--on={kind === p.kind} onclick={() => pickPreset(p)}>{p.label}</button>
    {/each}
  </div>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
</SettingsBlock>

{#if fresh}
  <SettingsBlock title={`Токен «${fresh.name}» — скопируйте сейчас`} hint={fresh.expires_at ? `Действует до ${when(fresh.expires_at)}. Показывается один раз.` : 'Бессрочный. Показывается один раз: на сервере хранится только отпечаток.'}>
    <div class="row">
      <input type="text" class="grow mono" readonly value={fresh.token} onfocus={(e) => e.currentTarget.select()} aria-label="Токен" />
      <button type="button" class="btn btn--accent" onclick={() => copy(fresh.token, 'token')}>
        {copied === 'token' ? 'Скопировано' : 'Копировать'}
      </button>
    </div>
    <div class="row">
      <pre class="snippet">{envSnippet}</pre>
      <button type="button" class="btn" onclick={() => copy(envSnippet, 'env')}>{copied === 'env' ? 'Скопировано' : 'Копировать как env'}</button>
    </div>
    <button type="button" class="btn btn--ghost done" onclick={() => (fresh = null)}>Я сохранил, скрыть</button>
  </SettingsBlock>
{/if}

<SettingsBlock title="Мои токены">
  {#if expiredCount > 0}
    <div class="row">
      <span class="tokens__meta">Просроченных: {expiredCount}</span>
      <button type="button" class="btn btn--ghost" onclick={cleanupExpired}>Удалить просроченные</button>
    </div>
  {/if}
  {#if tokens.length === 0}
    <EmptyState variant="inline" title="Токенов пока нет." />
  {:else}
    <ul class="tokens">
      {#each tokens as t (t.id)}
        <li class="tokens__row" class:tokens__row--expired={t.expired}>
          <span class="tokens__text">
            <span class="tokens__head">
              <span class="tokens__name">{t.name}</span>
              {#if t.kind}<span class="badge">{t.kind}</span>{/if}
              {#if t.device_id}<span class="badge badge--dim" title={`device_id: ${t.device_id}`}>устройство</span>{/if}
              {#if t.expired}<span class="badge badge--warn">просрочен</span>{/if}
            </span>
            {#if t.description}<span class="tokens__desc">{t.description}</span>{/if}
            <span class="tokens__meta">
              создан {when(t.created_at)} · использован {when(t.last_used_at)}{#if t.expires_at} · до {when(t.expires_at)}{/if}
            </span>
          </span>
          <button type="button" class="btn btn--danger tokens__x" onclick={() => revoke(t)}>Отозвать</button>
        </li>
      {/each}
    </ul>
  {/if}
</SettingsBlock>

<SettingsBlock title="Как подключить">
  <ul class="how">
    <li><b>HUD (оверлей)</b> — на ПК: переменные <code>QUESTS_API</code> и <code>QUESTS_API_TOKEN</code> (см. выше) перед запуском.</li>
    <li><b>MCP / агенты</b> — те же две переменные в окружении <code>quests-mcp</code>.</li>
    <li><b>Android-HUD</b> — сканируй QR выше; после входа в WebView приложение само выпустит и будет обновлять токен устройства.</li>
    <li><b>CLI</b> — <code>QUESTS_API</code> и <code>QUESTS_API_TOKEN</code>, затем <code>quests list</code>.</li>
    <li><b>Git</b> — BasicAuth с логином и API-токеном вместо пароля (строго привязан к пространству).</li>
  </ul>
  <p class="note">На <code>/api/*</code> пространство токена — дефолтное: клиенты вроде MCP могут передавать <code>X-Quests-Workspace</code> для любого пространства, где вы участник. На <code>/git/*</code> проверяется строгое совпадение пространства токена.</p>
</SettingsBlock>

<style>
  .form {
    display: grid;
    gap: 0.5rem;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  .row .btn {
    white-space: nowrap;
  }
  .grow {
    flex: 1 1 12rem;
    min-width: 0;
  }
  .ttl {
    min-height: 2.1rem;
    padding: 0 0.45rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
    background: var(--color-bg, #121212);
    color: var(--color-fg);
    font: inherit;
    font-size: 0.82rem;
  }
  .mono {
    font-family: var(--font-mono, monospace);
    font-size: 0.8rem;
  }
  .presets {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
  }
  .preset {
    height: 1.7rem;
    padding: 0 0.6rem;
    border: 1px solid var(--color-border, #333);
  }
  .preset--on {
    border-color: var(--color-accent, #c9a227);
    color: var(--color-accent, #c9a227);
  }
  .snippet {
    flex: 1 1 14rem;
    margin: 0;
    padding: 0.5rem 0.65rem;
    overflow-x: auto;
    font-family: var(--font-mono, monospace);
    font-size: 0.75rem;
    color: var(--color-fg);
    background: var(--color-bg, #121212);
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 6px);
  }
  .done {
    justify-self: start;
  }
  .tokens {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
  }
  .tokens__row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 0.75rem;
    padding: 0.5rem 0;
    border-top: 1px solid var(--color-border, #333);
  }
  .tokens__row:first-child {
    border-top: 0;
    padding-top: 0;
  }
  .tokens__row--expired {
    opacity: 0.65;
  }
  .tokens__text {
    display: grid;
    gap: 0.15rem;
    min-width: 0;
  }
  .tokens__head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem;
  }
  .tokens__name {
    font-size: var(--text-sm, 0.875rem);
    color: var(--color-fg);
    overflow-wrap: anywhere;
  }
  .tokens__desc {
    font-size: 0.78rem;
    color: color-mix(in srgb, var(--color-fg) 80%, transparent);
    overflow-wrap: anywhere;
  }
  .badge {
    padding: 0.05rem 0.35rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 4px);
    font-family: var(--font-mono, monospace);
    font-size: 0.68rem;
    color: var(--color-accent, #c9a227);
  }
  .badge--dim {
    color: var(--color-fg-muted, #9a9a9a);
  }
  .badge--warn {
    border-color: var(--color-danger, #b54a3a);
    color: var(--color-danger, #b54a3a);
  }
  .tokens__meta {
    font-size: 0.75rem;
    color: var(--color-fg-muted, #9a9a9a);
  }
  .tokens__x {
    white-space: nowrap;
  }
  .how {
    margin: 0;
    padding-left: 1.1rem;
    display: grid;
    gap: 0.3rem;
    font-size: 0.82rem;
    line-height: 1.4;
    color: var(--color-fg);
  }
  .how code {
    font-family: var(--font-mono, monospace);
    font-size: 0.78rem;
  }
  .note {
    margin: 0;
    font-size: 0.8rem;
    line-height: 1.4;
    color: var(--color-fg-muted, #9a9a9a);
  }
  .err {
    margin: 0;
    font-size: 0.82rem;
    color: var(--color-danger, #b54a3a);
  }
</style>
