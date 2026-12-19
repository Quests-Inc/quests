<script lang="ts">
  import { createCategory, deleteCategory, listCategories, updateCategory } from '@/shared/api/quests'
  import type { Category } from '@/shared/api/journal.gen'
  import Picker from '@/shared/ui/Picker.svelte'

  let { readonly = false }: { readonly?: boolean } = $props()

  let items = $state<Category[]>([])
  let loading = $state(true)
  let busy = $state(false)
  let error = $state('')

  let newLabel = $state('')
  let newColor = $state('#5a8a9a')

  let deletingId = $state<number | null>(null)
  let moveTo = $state<string>('')

  async function reload() {
    error = ''
    try {
      const rows = await listCategories()
      items = Array.isArray(rows) ? rows : []
    } catch (e: any) {
      error = e?.message || 'Не удалось загрузить разделы'
    } finally {
      loading = false
    }
  }

  $effect(() => {
    void reload()
  })

  async function add(e: Event) {
    e.preventDefault()
    const label = newLabel.trim()
    if (!label || busy || readonly) return
    busy = true
    error = ''
    try {
      const created = await createCategory({ label, color: newColor })
      items = [...items, created]
      newLabel = ''
    } catch (err: any) {
      error = err?.message || 'Не удалось создать раздел'
    } finally {
      busy = false
    }
  }

  async function savePatch(c: Category, patch: { label?: string; color?: string; sort_order?: number }) {
    if (busy || readonly) return
    if (patch.label !== undefined) {
      const t = patch.label.trim()
      if (!t || t === c.label) return
      patch = { ...patch, label: t }
    }
    busy = true
    error = ''
    try {
      const updated = await updateCategory(c.id, patch)
      items = items.map((x) => (x.id === c.id ? updated : x))
    } catch (err: any) {
      error = err?.message || 'Не удалось обновить раздел'
    } finally {
      busy = false
    }
  }

  async function move(idx: number, delta: -1 | 1) {
    const target = idx + delta
    if (target < 0 || target >= items.length || busy || readonly) return
    const next = [...items]
    const [picked] = next.splice(idx, 1)
    next.splice(target, 0, picked)
    busy = true
    error = ''
    try {
      const updated: Category[] = []
      for (let i = 0; i < next.length; i++) {
        const row = next[i]
        if (row.sort_order !== i) {
          updated.push(await updateCategory(row.id, { sort_order: i }))
        } else {
          updated.push(row)
        }
      }
      items = updated
    } catch (err: any) {
      error = err?.message || 'Не удалось изменить порядок'
    } finally {
      busy = false
    }
  }

  function startDelete(id: number) {
    deletingId = id
    moveTo = ''
  }

  async function confirmDelete(id: number) {
    if (busy || readonly) return
    busy = true
    error = ''
    try {
      const target = moveTo === '' ? null : Number(moveTo)
      await deleteCategory(id, target)
      items = items.filter((x) => x.id !== id)
      deletingId = null
    } catch (err: any) {
      error = err?.message || 'Не удалось удалить раздел'
    } finally {
      busy = false
    }
  }
</script>

<div class="cats">
  {#if loading}
    <p class="cats__note">Загрузка…</p>
  {:else if items.length === 0}
    <p class="cats__note">Разделов пока нет — всё попадает в «Без раздела».</p>
  {:else}
    <ul class="cats__list">
      {#each items as c, i (c.id)}
        <li class="cats__item">
          <div class="cats__row">
            <input
              type="color"
              class="cats__color"
              value={c.color || '#9a9a9a'}
              disabled={busy || readonly}
              aria-label="Цвет раздела {c.label}"
              onchange={(e) => savePatch(c, { color: e.currentTarget.value })}
            />
            <input
              type="text"
              class="cats__label"
              value={c.label}
              maxlength="60"
              disabled={busy || readonly}
              aria-label="Название раздела"
              onblur={(e) => savePatch(c, { label: e.currentTarget.value })}
              onkeydown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  e.currentTarget.blur()
                }
              }}
            />
            {#if !readonly}
              <div class="cats__actions">
                <button
                  type="button"
                  class="btn btn--ghost cats__move"
                  disabled={busy || i === 0}
                  title="Выше"
                  aria-label="Переместить выше"
                  onclick={() => move(i, -1)}
                >↑</button>
                <button
                  type="button"
                  class="btn btn--ghost cats__move"
                  disabled={busy || i === items.length - 1}
                  title="Ниже"
                  aria-label="Переместить ниже"
                  onclick={() => move(i, 1)}
                >↓</button>
                <button
                  type="button"
                  class="btn btn--ghost cats__del"
                  disabled={busy}
                  title="Удалить раздел"
                  aria-label="Удалить раздел {c.label}"
                  onclick={() => startDelete(c.id)}
                >×</button>
              </div>
            {/if}
          </div>
          {#if deletingId === c.id}
            <div class="cats__confirm">
              <span class="cats__note">Квесты и квестлайны:</span>
              <Picker
                options={items.filter((x) => x.id !== c.id).map((other) => ({ id: String(other.id), label: `Перенести в «${other.label}»`, color: other.color }))}
                bind:value={moveTo}
                noneLabel="Сбросить в «Без раздела»"
                label="Куда перенести сущности"
                disabled={busy}
                searchable={false}
                inline
              />
              <button type="button" class="btn btn--danger-solid" disabled={busy} onclick={() => confirmDelete(c.id)}>Удалить</button>
              <button type="button" class="btn btn--ghost" disabled={busy} onclick={() => (deletingId = null)}>Отмена</button>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if !readonly}
    <form class="cats__add" onsubmit={add}>
      <input type="color" class="cats__color" bind:value={newColor} disabled={busy} aria-label="Цвет нового раздела" />
      <input type="text" class="cats__label" placeholder="Новый раздел" maxlength="60" bind:value={newLabel} disabled={busy} />
      <button type="submit" class="btn" disabled={busy || !newLabel.trim()}>Добавить</button>
    </form>
  {/if}

  {#if error}<p class="cats__err" role="alert">{error}</p>{/if}
</div>

<style>
  .cats { display: grid; gap: 0.5rem; }
  .cats__list { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.35rem; }
  .cats__item { display: grid; gap: 0.35rem; }
  .cats__row, .cats__add, .cats__confirm { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem; }
  .cats__color {
    width: 2rem;
    height: 2rem;
    padding: 0.15rem;
    border: 1px solid var(--color-border, #333);
    border-radius: var(--radius-sm, 4px);
    background: transparent;
    cursor: pointer;
  }
  .cats__label { flex: 1 1 10rem; min-width: 0; }
  .cats__actions { display: flex; gap: 0.2rem; }
  .cats__move, .cats__del { padding-inline: 0.45rem; }
  .cats__confirm { padding: 0.35rem 0.5rem; background: var(--color-bg-subtle, rgba(255, 255, 255, 0.03)); border-radius: var(--radius-sm, 4px); }
  .cats__note { margin: 0; font-size: 0.8rem; color: var(--color-fg-muted, #9a9a9a); }
  .cats__err { margin: 0; font-size: 0.82rem; color: var(--color-danger, #b54a3a); }
</style>
