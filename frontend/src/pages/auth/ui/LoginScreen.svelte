<script lang="ts">
  // Sign-in gate. Rendered instead of the journal whenever the instance
  // requires accounts and no valid session cookie is present.
  import { ApiError, login, loginMfa } from '@/shared/api/client.ts'
  import PasswordField from '@/shared/ui/PasswordField.svelte'
  import AuthShell from './AuthShell.svelte'

  let {
    onAuthenticated,
    backLabel = '',
    onBack,
  }: {
    onAuthenticated: (username: string) => void
    backLabel?: string
    onBack?: () => void
  } = $props()

  let username = $state('')
  let password = $state('')
  let busy = $state(false)
  let error = $state('')
  /** Set once the password was right and the account wants a second factor. */
  let mfaToken = $state('')
  let code = $state('')
  let recoveryMode = $state(false)
  let codeInput = $state<HTMLInputElement | null>(null)

  async function submit(event?: { preventDefault: () => void }) {
    event?.preventDefault()
    if (busy) return
    error = ''
    busy = true
    try {
      const normalized = mfaToken && !recoveryMode ? code.replace(/[\s-]/g, '') : code.trim()
      const res = mfaToken ? await loginMfa(mfaToken, normalized) : await login(username.trim(), password)
      if (res?.mfa_required && res.mfa_token) {
        password = ''
        mfaToken = res.mfa_token
        code = ''
        recoveryMode = false
        return
      }
      password = ''
      code = ''
      onAuthenticated(res?.username ?? username.trim())
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      const errCode = err instanceof ApiError ? err.code : undefined
      if (mfaToken) {
        code = ''
        if (errCode === 'mfa_expired') {
          mfaToken = ''
          recoveryMode = false
        } else {
          queueMicrotask(() => codeInput?.focus())
        }
      }
    } finally {
      busy = false
    }
  }

  function onCodeInput() {
    if (error) error = ''
    if (recoveryMode) return
    const digits = code.replace(/\D/g, '').slice(0, 6)
    if (digits !== code) code = digits
    if (digits.length === 6 && !busy) {
      void submit()
    }
  }
</script>

<AuthShell onsubmit={submit}>
  <p class="hint">Журнал закрыт — войдите в аккаунт.</p>

  {#if mfaToken}
    <p class="hint">
      {recoveryMode
        ? 'Введите один из резервных кодов восстановления.'
        : 'Введите 6 цифр из приложения-аутентификатора — вход выполнится автоматически.'}
    </p>
    <label>
      <span>{recoveryMode ? 'Код восстановления' : 'Код'}</span>
      <!-- svelte-ignore a11y_autofocus -->
      <input
        bind:this={codeInput}
        name="code"
        type="text"
        inputmode={recoveryMode ? 'text' : 'numeric'}
        maxlength={recoveryMode ? 32 : 6}
        autocomplete="one-time-code"
        autocapitalize="none"
        spellcheck="false"
        placeholder={recoveryMode ? 'XXXX-XXXX' : '123456'}
        autofocus
        bind:value={code}
        oninput={onCodeInput}
        disabled={busy}
      />
    </label>
  {:else}
    <label>
      <span>Логин</span>
      <!-- svelte-ignore a11y_autofocus -->
      <input
        name="username"
        type="text"
        autocomplete="username"
        autocapitalize="none"
        autocorrect="off"
        spellcheck="false"
        autofocus
        bind:value={username}
        oninput={() => error && (error = '')}
        disabled={busy}
      />
    </label>

    <PasswordField bind:value={password} disabled={busy} />
  {/if}

  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}

  <button type="submit" disabled={busy || (mfaToken ? !code.trim() : !username.trim() || !password)}>
    {busy ? 'Проверяем…' : mfaToken ? 'Подтвердить' : 'Войти'}
  </button>

  {#if mfaToken}
    <button
      type="button"
      class="link"
      disabled={busy}
      onclick={() => {
        recoveryMode = !recoveryMode
        code = ''
        error = ''
        queueMicrotask(() => codeInput?.focus())
      }}
    >
      {recoveryMode ? 'Ввести 6-значный код' : 'Использовать код восстановления'}
    </button>
    <button
      type="button"
      class="link"
      disabled={busy}
      onclick={() => {
        mfaToken = ''
        code = ''
        recoveryMode = false
        error = ''
      }}
    >
      ← другой аккаунт
    </button>
  {:else if backLabel && onBack}
    <button type="button" class="link" disabled={busy} onclick={onBack}>{backLabel}</button>
  {/if}
</AuthShell>
