<script lang="ts">
  import SettingsBlock from './SettingsBlock.svelte'
  import EmptyState from '@/shared/ui/EmptyState.svelte'
  import Icon from '@/shared/ui/Icon.svelte'
  import Picker from '@/shared/ui/Picker.svelte'
  import Toggle from '@/shared/ui/Toggle.svelte'
  import { setTextSuggestOn, setTextSuggestWords, textSuggestOn, textSuggestWords } from '@/shared/model/textSuggest.svelte.ts'
  import {
    getMyLLM, createLLMAgent, updateLLMAgent, deleteLLMAgent, testMyLLM, setLLMRole,
  } from '@/shared/api/client.ts'
  import type { AgentView, LLMView } from '@/shared/api/assistant.gen'

  let info = $state<LLMView | null>(null)
  let loadError = $state('')
  let editing = $state<number | 'new' | null>(null)
  let name = $state('')
  let provider = $state('groq')
  let baseUrl = $state('')
  let model = $state('')
  let apiKey = $state('')
  let busy = $state(false)
  let note: { kind: 'ok' | 'err', text: string } | null = $state(null)

  const preset = $derived(info?.providers?.find((p) => p.id === provider))
  const editingAgent = $derived(typeof editing === 'number' ? info?.agents.find((a) => a.id === editing) : undefined)

  function apply(v: LLMView) {
    info = v
    apiKey = ''
  }

  $effect(() => {
    getMyLLM().then(apply).catch((e) => (loadError = e.message || String(e)))
  })

  function openNew() {
    editing = 'new'
    name = ''
    provider = 'groq'
    baseUrl = ''
    model = ''
    apiKey = ''
    note = null
  }

  function openEdit(a: AgentView) {
    editing = a.id
    name = a.name
    provider = a.provider
    baseUrl = a.base_url
    model = a.model
    apiKey = ''
    note = null
  }

  const form = () => ({
    name, provider, base_url: baseUrl, model, api_key: apiKey,
    agent_id: typeof editing === 'number' ? editing : 0,
  })

  async function run(fn: () => Promise<void>) {
    busy = true
    note = null
    try {
      await fn()
    } catch (e) {
      note = { kind: 'err', text: e instanceof Error ? e.message : String(e) }
    } finally {
      busy = false
    }
  }

  const save = () =>
    run(async () => {
      const body = form()
      apply(editing === 'new' ? await createLLMAgent(body) : await updateLLMAgent(editing as number, body))
      editing = null
      note = { kind: 'ok', text: 'Сохранено' }
    })

  const test = () =>
    run(async () => {
      const r = await testMyLLM(form())
      note = r.ok ? { kind: 'ok', text: 'Провайдер отвечает' } : { kind: 'err', text: r.detail || 'Не удалось' }
    })

  const remove = (id: number) =>
    run(async () => {
      apply(await deleteLLMAgent(id))
      if (editing === id) editing = null
      note = { kind: 'ok', text: 'Агент удалён' }
    })

  const assign = (role: string, raw: string) =>
    run(async () => {
      apply(await setLLMRole(role, raw ? Number(raw) : 0))
    })
</script>

{#if loadError}
  <p class="err">{loadError}</p>
{:else if info}
  <SettingsBlock
    title="Агенты"
    hint="Несколько моделей на аккаунт. Командное поле и Telegram берут роль «Команды». Текст — свои задачи и свою модель, и не подставляет чужую, если роль пуста."
  >
    {#if !info.storage}
      <p class="muted">На этом сервере личный ключ не хранится — ассистент берёт ключ из окружения сервера.</p>
    {:else}
      {#if info.agents.length === 0}
        <p class="muted">Пока ни одного агента.</p>
      {:else}
        <ul class="agents">
          {#each info.agents as a (a.id)}
            <li>
              <span class="agent-name">{a.name}</span>
              <span class="muted">{a.model || a.provider}{a.has_key ? ` · ключ ${a.key_hint}` : ''}</span>
              <span class="row-actions">
                <button type="button" class="btn" disabled={busy} onclick={() => openEdit(a)}>Изменить</button>
                <button type="button" class="btn btn--danger-solid" disabled={busy} onclick={() => remove(a.id)}>Удалить</button>
              </span>
            </li>
          {/each}
        </ul>
      {/if}

      {#if editing == null}
        <button type="button" class="btn" disabled={busy} onclick={openNew}>Добавить агента</button>
      {:else}
        <div class="form">
          <label class="field">
            <span>Имя</span>
            <input type="text" bind:value={name} maxlength="40" autocomplete="off" />
          </label>
          <label class="field">
            <span>Провайдер</span>
            <Picker
              options={info.providers.map((p) => ({
                id: p.id,
                label: `${p.label}${p.id === 'local' && !info.local_allowed ? ' — выключено на сервере' : ''}`,
                disabled: p.id === 'local' && !info.local_allowed,
              }))}
              bind:value={provider}
              label="Провайдер"
              searchable={false}
              allowNone={false}
              showDot={false}
            />
          </label>
          {#if preset?.editable_base}
            <label class="field">
              <span>Адрес API</span>
              <input
                type="text"
                bind:value={baseUrl}
                placeholder={provider === 'local' ? 'http://127.0.0.1:11434/v1' : 'https://api.example.com/v1'}
                autocomplete="off"
                spellcheck="false"
              />
            </label>
          {/if}
          <label class="field">
            <span>Модель</span>
            <input type="text" bind:value={model} placeholder={preset?.default_model || 'название модели'} autocomplete="off" spellcheck="false" />
          </label>
          <label class="field">
            <span>Ключ API</span>
            <input
              type="password"
              bind:value={apiKey}
              autocomplete="new-password"
              spellcheck="false"
              placeholder={editingAgent?.has_key ? `задан ${editingAgent.key_hint} — пусто, чтобы оставить` : provider === 'local' ? 'можно пустым' : 'вставьте ключ'}
            />
          </label>
          <div class="actions">
            <button type="button" class="btn" disabled={busy} onclick={test}>Проверить</button>
            <button type="button" class="btn btn--primary" disabled={busy || !name.trim()} onclick={save}>Сохранить</button>
            <button type="button" class="btn" disabled={busy} onclick={() => (editing = null)}>Отмена</button>
          </div>
        </div>
      {/if}
      {#if note}<p class={note.kind === 'ok' ? 'ok' : 'err'}>{note.text}</p>{/if}
      {#if info.local_allowed}
        <p class="muted">Локальный адрес — этот компьютер, IP локальной сети или Tailscale. Имя хоста не принимается.</p>
      {/if}
    {/if}
  </SettingsBlock>

  {#if info.storage}
    <SettingsBlock title="Кто что делает" hint="Пустая роль ничего не вызывает.">
      {#each info.roles as role (role.id)}
        <div class="role">
          <label class="field">
            <span>{role.label}</span>
            <Picker
              options={info.agents.map((a) => ({ id: String(a.id), label: a.name }))}
              value={role.agent_id != null ? String(role.agent_id) : ''}
              noneLabel="Не назначен"
              label={role.label}
              disabled={busy}
              searchable={false}
              showDot={false}
              onChange={(v) => assign(role.id, v)}
            />
            <span class="muted">{role.hint}</span>
          </label>
          <details class="role-settings">
            <summary>
              <span>Настройки</span>
              <span class="role-settings__chev" aria-hidden="true"><Icon name="chevron-right" size={12} /></span>
            </summary>
            {#if role.id === 'text'}
              <Toggle
                label="Подсказывать продолжение фразы"
                align="end"
                bind:checked={() => textSuggestOn(), (v) => setTextSuggestOn(v)}
              />
              <label class="field words">
                <span>Слов в подсказке</span>
                <input
                  type="number"
                  min="1"
                  max="8"
                  step="1"
                  value={textSuggestWords()}
                  onchange={(e) => setTextSuggestWords(Number(e.currentTarget.value))}
                />
              </label>
            {:else}
              <EmptyState variant="inline" title="Пока пусто." />
            {/if}
          </details>
        </div>
      {/each}
    </SettingsBlock>
  {/if}

  <SettingsBlock title="Что уходит провайдеру">
    <p class="muted">
      Текст запроса и названия разделов (подсказка для модели). Ключ хранится в зашифрованном виде и не
      показывается обратно. Свои пределы Квестов, не провайдера: до {info.text_limit} символов за запрос
      и не больше 20 запросов за 10 минут.
    </p>
  </SettingsBlock>
{/if}

<style>
  .field {
    display: grid;
    gap: 0.25rem;
    font-size: var(--text-sm, 0.875rem);
  }
  .field > span {
    color: var(--color-fg-muted, #9a9a9a);
    font-size: 0.78rem;
  }
  .words input {
    width: 4.5rem;
  }
  .role {
    display: grid;
    gap: 0.45rem;
  }
  .role-settings {
    border: 1px solid var(--color-border, #333);
    border-radius: 0.6rem;
    background: color-mix(in srgb, var(--color-bg, #121212) 72%, transparent);
    padding: 0.4rem 0.7rem 0.55rem;
  }
  .role-settings > summary {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    cursor: pointer;
    list-style: none;
    font-size: 0.78rem;
    color: var(--color-fg-muted, #9a9a9a);
  }
  .role-settings > summary::-webkit-details-marker {
    display: none;
  }
  .role-settings__chev {
    display: inline-flex;
    margin-left: auto;
    color: var(--color-fg-subtle, #6e6e6e);
    transition: transform 0.15s ease;
  }
  .role-settings[open] > summary .role-settings__chev {
    transform: rotate(90deg);
  }
  .role-settings[open] > summary {
    margin-bottom: 0.45rem;
  }
  @media (prefers-reduced-motion: reduce) {
    .role-settings__chev {
      transition: none;
    }
  }
  .role-settings .muted {
    margin: 0;
  }
  .form, .agents {
    display: grid;
    gap: 0.5rem;
  }
  .agents {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .agents li {
    display: flex;
    align-items: center;
    gap: 0.5rem 0.75rem;
  }
  .agent-name {
    font-weight: 600;
  }
  .row-actions, .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .row-actions {
    margin-left: auto;
    flex: 0 0 auto;
  }
  .muted {
    margin: 0;
    font-size: 0.8rem;
    line-height: 1.4;
    color: var(--color-fg-muted, #9a9a9a);
  }
  .ok {
    margin: 0;
    font-size: 0.85rem;
    color: var(--color-success, #8ec07c);
  }
  .err {
    margin: 0;
    font-size: 0.85rem;
    color: var(--color-danger, #b54a3a);
  }
</style>
