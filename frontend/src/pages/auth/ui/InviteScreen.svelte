<script lang="ts">
  // Opened from an invitation link (?invite=…). Joins the workspace with the
  // current account, or signs up a new account through the link.
  import { onMount } from 'svelte'
  import { fetchInvite, acceptInvite } from '@/shared/api/client.ts'
  import PasswordField from '@/shared/ui/PasswordField.svelte'
  import AuthShell from './AuthShell.svelte'
  import LoginScreen from './LoginScreen.svelte'

  let { token }: { token: string } = $props()

  let info = $state<{ workspace: string; authenticated: boolean } | null>(null)
  let invalid = $state(false)
  let wantLogin = $state(false)
  let username = $state('')
  let password = $state('')
  let busy = $state(false)
  let error = $state('')

  async function load() {
    try {
      info = await fetchInvite(token)
    } catch {
      invalid = true
    }
  }
  onMount(load)

  function home() {
    location.replace('/')
  }

  async function join(event: { preventDefault: () => void }) {
    event?.preventDefault()
    if (busy) return
    busy = true
    error = ''
    try {
      await acceptInvite(token, info?.authenticated ? {} : { username: username.trim(), password })
      home()
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      busy = false
    }
  }

  async function afterLogin() {
    wantLogin = false
    await load()
  }
</script>

{#if wantLogin}
  <LoginScreen onAuthenticated={afterLogin} backLabel="← вернуться к приглашению" onBack={() => (wantLogin = false)} />
{:else}
  <AuthShell onsubmit={join}>
    {#if invalid}
      <p class="hint">Ссылка недействительна, уже использована или устарела.</p>
      <button type="button" class="auth-primary" onclick={home}>На главную</button>
    {:else if !info}
      <p class="hint">Проверяем приглашение…</p>
    {:else if info.authenticated}
      <p class="hint">Вас приглашают в пространство «{info.workspace}».</p>
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      <button type="submit" disabled={busy}>{busy ? 'Вступаем…' : 'Вступить'}</button>
    {:else}
      <p class="hint">Вас приглашают в пространство «{info.workspace}». Создайте аккаунт.</p>
      <label>
        <span>Логин</span>
        <input
          name="username"
          type="text"
          autocomplete="username"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          bind:value={username}
          oninput={() => error && (error = '')}
          disabled={busy}
        />
      </label>
      <PasswordField
        label="Пароль (не короче 8 символов)"
        name="password"
        autocomplete="new-password"
        bind:value={password}
        disabled={busy}
      />
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      <button type="submit" disabled={busy || !username.trim() || password.length < 8}>
        {busy ? 'Создаём…' : 'Создать аккаунт и вступить'}
      </button>
      <button type="button" class="link" onclick={() => (wantLogin = true)}>Уже есть аккаунт — войти</button>
    {/if}
  </AuthShell>
{/if}
