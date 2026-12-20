<script lang="ts">
  import { onMount } from 'svelte'
  import SettingsBlock from './SettingsBlock.svelte'
  import MfaBlock from './MfaBlock.svelte'
  import PasswordField from '@/shared/ui/PasswordField.svelte'
  import {
    changePassword,
    fetchSessions,
    revokeOtherSessions,
    revokeSession,
    type SessionRow,
  } from '@/shared/api/client.ts'

  let { username = '', onLogout }: { username?: string; onLogout: () => void } = $props()

  let sessions = $state<SessionRow[]>([])
  let sessionsError = $state('')
  let sessionsBusy = $state(false)

  let curPassword = $state('')
  let newPassword = $state('')
  let revokeOthersOnPw = $state(true)
  let pwBusy = $state(false)
  let pwError = $state('')
  let pwOk = $state('')

  const otherSessionsCount = $derived(sessions.filter((s) => !s.current).length)

  async function loadSessions() {
    try {
      sessions = (await fetchSessions())?.sessions ?? []
      sessionsError = ''
    } catch (e) {
      sessionsError = e instanceof Error ? e.message : 'Не удалось загрузить сессии'
    }
  }
  onMount(loadSessions)

  async function dropSession(id: number) {
    sessionsBusy = true
    sessionsError = ''
    try {
      await revokeSession(id)
      sessions = sessions.filter((s) => s.id !== id)
    } catch (e) {
      sessionsError = e instanceof Error ? e.message : 'Не удалось завершить сессию'
    } finally {
      sessionsBusy = false
    }
  }

  async function dropOthers() {
    if (!confirm('Завершить все остальные сессии?')) return
    sessionsBusy = true
    sessionsError = ''
    try {
      await revokeOtherSessions()
      await loadSessions()
    } catch (e) {
      sessionsError = e instanceof Error ? e.message : 'Не удалось завершить сессии'
    } finally {
      sessionsBusy = false
    }
  }

  async function submitPassword(e: SubmitEvent) {
    e.preventDefault()
    if (pwBusy) return
    pwBusy = true
    pwError = ''
    pwOk = ''
    try {
      await changePassword(curPassword, newPassword, revokeOthersOnPw)
      curPassword = ''
      newPassword = ''
      pwOk = 'Пароль обновлён.'
      if (revokeOthersOnPw) await loadSessions()
    } catch (err) {
      pwError = err instanceof Error ? err.message : 'Не удалось сменить пароль'
    } finally {
      pwBusy = false
    }
  }

  function when(iso: string | null | undefined) {
    if (!iso) return '—'
    const d = new Date(iso.endsWith('Z') ? iso : iso.replace(' ', 'T') + 'Z')
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('ru-RU', { dateStyle: 'short', timeStyle: 'short' })
  }

  function shortAgent(ua: string) {
    if (!ua) return 'Неизвестный клиент'
    const browser = /Edg\//.test(ua)
      ? 'Edge'
      : /Chrome\//.test(ua)
        ? 'Chrome'
        : /Firefox\//.test(ua)
          ? 'Firefox'
          : /Safari\//.test(ua)
            ? 'Safari'
            : ua.slice(0, 32)
    const os = /Android/.test(ua)
      ? 'Android'
      : /iPhone|iPad/.test(ua)
        ? 'iOS'
        : /Linux/.test(ua)
          ? 'Linux'
          : /Windows/.test(ua)
            ? 'Windows'
            : /Mac OS/.test(ua)
              ? 'macOS'
              : ''
    return os ? `${browser} · ${os}` : browser
  }
</script>

<SettingsBlock title="Аккаунт">
  <div class="row">
    <span class="name">{username || 'вы вошли'}</span>
    <button type="button" class="btn btn--danger-solid" onclick={onLogout}>Выйти</button>
  </div>
</SettingsBlock>

<SettingsBlock title="Смена пароля">
  <form class="pw-form" onsubmit={submitPassword}>
    <PasswordField label="Текущий пароль" name="current-password" autocomplete="current-password" bind:value={curPassword} disabled={pwBusy} />
    <PasswordField label="Новый пароль (не короче 8 символов)" name="new-password" autocomplete="new-password" bind:value={newPassword} disabled={pwBusy} />
    <label class="chk">
      <input type="checkbox" bind:checked={revokeOthersOnPw} disabled={pwBusy} />
      <span>Завершить остальные сессии</span>
    </label>
    {#if pwError}<p class="err" role="alert">{pwError}</p>{/if}
    {#if pwOk}<p class="ok" role="status">{pwOk}</p>{/if}
    <button type="submit" class="btn btn--accent submit" disabled={pwBusy || !curPassword || newPassword.length < 8}>
      {pwBusy ? 'Сохраняем…' : 'Сменить пароль'}
    </button>
  </form>
</SettingsBlock>

<MfaBlock />

<SettingsBlock title="Активные сессии">
  {#if otherSessionsCount > 0}
    <div class="row">
      <span class="meta">Других устройств: {otherSessionsCount}</span>
      <button type="button" class="btn btn--ghost" disabled={sessionsBusy} onclick={dropOthers}>Завершить остальные</button>
    </div>
  {/if}
  {#if sessionsError}<p class="err" role="alert">{sessionsError}</p>{/if}
  {#if sessions.length === 0}
    <p class="meta">Нет данных о сессиях.</p>
  {:else}
    <ul class="sess">
      {#each sessions as s (s.id)}
        <li class="sess__row">
          <div class="sess__text">
            <span class="sess__head">
              <span class="sess__agent" title={s.user_agent}>{shortAgent(s.user_agent)}</span>
              {#if s.current}<span class="badge">текущая</span>{/if}
            </span>
            <span class="meta">
              активность {when(s.last_seen_at ?? s.created_at)} · до {when(s.expires_at)}
            </span>
          </div>
          {#if !s.current}
            <button type="button" class="btn btn--danger" disabled={sessionsBusy} onclick={() => dropSession(s.id)}>Завершить</button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</SettingsBlock>

<style>
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .name {
    font-size: var(--text-sm, 0.875rem);
    color: var(--color-fg);
  }
  .pw-form {
    display: grid;
    gap: 0.6rem;
  }
  .chk {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.82rem;
    color: var(--color-fg-muted);
    cursor: pointer;
  }
  .chk input {
    width: auto;
    margin: 0;
  }
  .submit {
    justify-self: start;
  }
  .sess {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
  }
  .sess__row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 0.75rem;
    padding: 0.5rem 0;
    border-top: 1px solid var(--color-border, #333);
  }
  .sess__row:first-child {
    border-top: 0;
    padding-top: 0;
  }
  .sess__text {
    display: grid;
    gap: 0.15rem;
    min-width: 0;
  }
  .sess__head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }
  .sess__agent {
    font-size: var(--text-sm, 0.875rem);
    color: var(--color-fg);
  }
  .badge {
    padding: 0.05rem 0.35rem;
    border: 1px solid var(--color-accent, #c9a227);
    border-radius: var(--radius-sm, 4px);
    font-family: var(--font-mono, monospace);
    font-size: 0.68rem;
    color: var(--color-accent, #c9a227);
  }
  .meta {
    font-size: 0.75rem;
    color: var(--color-fg-muted, #9a9a9a);
  }
  .err {
    margin: 0;
    font-size: 0.82rem;
    color: var(--color-danger, #b54a3a);
  }
  .ok {
    margin: 0;
    font-size: 0.82rem;
    color: var(--color-success, #8ec07c);
  }
</style>
