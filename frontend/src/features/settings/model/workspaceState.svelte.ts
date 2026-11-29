import {
  fetchWorkspaces,
  setWorkspaceAppearance,
  setWorkspaceDetails,
  setWorkspaceSlug,
  createWorkspace,
  switchWorkspace,
  fetchMembers,
  removeMember,
  createInvite,
  renameWorkspace,
  deleteWorkspace,
  importWorkspace,
  uploadWorkspaceIcon,
  clearWorkspaceIcon,
} from '@/shared/api/client.ts'
import { replaceSearch, searchAfterWorkspaceSwitch, navigationScope } from '@/shared/lib/urlSearch.ts'

/** Workspaces of the signed-in account, shared by the settings sections.
 * Switching / creating / deleting reloads the page: every list in the app belongs to one workspace. */
export const wsx = $state({
  loaded: false,
  list: [],
  current: 0,
  members: [],
  myRole: '',
  /** Attachment bytes the current workspace keeps, and its cap (0 = none). */
  attachmentsUsed: 0,
  attachmentsQuota: 0,
  busy: false,
  error: '',
  notice: '',
})

/** Браузерное окружение, которое можно подменить в тестах: перезагрузка страницы и адрес сервера. */
export const env = { reload: () => location.reload(), origin: () => location.origin }

function reloadWorkspace() {
  navigationScope(true)
  replaceSearch(searchAfterWorkspaceSwitch(location.search))
  env.reload()
}

export function currentWorkspaceName() {
  return wsx.list.find((w: { id: any }) => w.id === wsx.current)?.name ?? ''
}

/** The header needs only the list, not the account/member management data. */
export async function loadWorkspaceList() {
  try {
    const r = await fetchWorkspaces()
    wsx.list = r?.workspaces ?? []
    wsx.current = r?.current ?? 0
    wsx.attachmentsUsed = r?.attachments_used ?? 0
    wsx.attachmentsQuota = r?.attachments_quota ?? 0
    wsx.loaded = true
    wsx.myRole = wsx.list.find((w: { id: number }) => w.id === wsx.current)?.role ?? ''
  } catch {
    wsx.loaded = false
  }
}

export async function loadWorkspaceState(withMembers = true) {
  await loadWorkspaceList()
  if (!wsx.loaded || !wsx.current || !withMembers) return
  try {
    const m = await fetchMembers(wsx.current)
    wsx.members = m?.members ?? []
    wsx.myRole = m?.role ?? ''
  } catch {
    wsx.members = []
  }
}

/** Runs a mutation with the shared busy/error handling. */
async function act(fn: () => Promise<unknown>, failure: string) {
  if (wsx.busy) return false
  wsx.busy = true
  wsx.error = ''
  try {
    await fn()
    return true
  } catch (e) {
    wsx.error = e?.message || failure
    return false
  } finally {
    wsx.busy = false
  }
}

export async function pickWorkspace(id: number) {
  if (id === wsx.current) return
  if (await act(() => switchWorkspace(id), 'не удалось переключить')) reloadWorkspace()
}

export async function addWorkspace(
  name: string,
  appearance?: { color: string; icon: string },
  pendingFile?: File | null
) {
  if (!name.trim()) return false
  let created = 0
  const ok = await act(async () => {
    const w = await createWorkspace(name.trim(), appearance)
    created = w.id
    if (pendingFile) await uploadWorkspaceIcon(created, pendingFile)
    await switchWorkspace(w.id)
  }, 'не удалось создать')
  if (ok) reloadWorkspace()
  return ok
}

export async function saveName(name: string) {
  const n = name.trim()
  if (!n || n === currentWorkspaceName()) return
  await act(async () => {
    await renameWorkspace(wsx.current, n)
    wsx.list = wsx.list.map((w: { id: any }) => (w.id === wsx.current ? { ...w, name: n } : w))
  }, 'не удалось переименовать')
}

export async function removeCurrent(confirmName: string) {
  if (await act(() => deleteWorkspace(wsx.current, confirmName.trim()), 'не удалось удалить')) reloadWorkspace()
}

/** @returns the one-time link, or '' on failure */
export async function newInvite(): Promise<string> {
  let url = ''
  await act(async () => {
    const r = await createInvite(wsx.current)
    url = env.origin() + r.path
  }, 'не удалось создать приглашение')
  return url
}

export async function dropMember(m: { username: any; user_id: number }, me: any) {
  const self = m.username === me
  if (!confirm(self ? 'Выйти из этого пространства?' : `Убрать ${m.username} из пространства?`)) return
  const ok = await act(() => removeMember(wsx.current, m.user_id), 'не удалось убрать')
  if (!ok) return
  if (self) reloadWorkspace()
  else wsx.members = wsx.members.filter((x: { user_id: any }) => x.user_id !== m.user_id)
}

export async function doImport(file: Blob | File, secrets: any) {
  wsx.notice = ''
  const ok = await act(async () => {
    const r = await importWorkspace(file, { secrets })
    const rep = r.report || {}
    wsx.notice = `Создано пространство «${r.name}». Команд без раннера убрано: ${rep.stripped_commands ?? 0}, битых ссылок: ${rep.dangling_refs ?? 0}.`
    await switchWorkspace(r.workspace_id)
  }, 'не удалось импортировать')
  if (ok) setTimeout(() => reloadWorkspace(), 1800)
}

export async function saveWorkspaceDetails(id: number, name: string, color: string, icon: string) {
  return act(async () => {
    await setWorkspaceDetails(id, name.trim(), color, icon)
    wsx.list = wsx.list.map((w: { id: number }) => (w.id === id ? { ...w, name: name.trim(), color, icon } : w))
  }, 'не удалось сохранить пространство')
}

/** Applies the picked custom icon after a details save; refreshes the cached list rows. */
async function applyIcon(id: number, pendingFile: File | null, clearCustom: boolean) {
  if (!pendingFile && !clearCustom) return
  const row = pendingFile ? await uploadWorkspaceIcon(id, pendingFile) : await clearWorkspaceIcon(id)
  wsx.list = wsx.list.map((w: { id: number }) =>
    w.id === id ? { ...w, icon: row.icon, custom_icon: row.custom_icon ?? null, icon_url: row.icon_url ?? null } : w
  )
}

export async function saveWorkspaceDetailsWithIcon(
  id: number,
  name: string,
  color: string,
  icon: string,
  pendingFile: File | null,
  clearCustom: boolean
) {
  const ok = await saveWorkspaceDetails(id, name, color, icon)
  if (!ok) return false
  return act(() => applyIcon(id, pendingFile, clearCustom), 'не удалось сохранить иконку')
}

export async function saveWorkspaceAppearanceWithIcon(
  color: string,
  icon: string,
  pendingFile: File | null,
  clearCustom: boolean
) {
  const ok = await act(async () => {
    await setWorkspaceAppearance(wsx.current, color, icon)
    wsx.list = wsx.list.map((w: { id: number }) => (w.id === wsx.current ? { ...w, color, icon } : w))
  }, 'не удалось сохранить оформление')
  if (!ok) return false
  return act(() => applyIcon(wsx.current, pendingFile, clearCustom), 'не удалось сохранить иконку')
}

export async function saveWorkspaceSlug(slug: string) {
  await act(async () => {
    await setWorkspaceSlug(wsx.current, slug)
    await loadWorkspaceList()
  }, 'не удалось сохранить slug')
}
