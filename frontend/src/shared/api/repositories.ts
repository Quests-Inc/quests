import { repositoryRefs } from '@/shared/lib/repositoryRefs.svelte.ts'

import { request } from './http.ts'
export type RepositoryLink = { kind: 'quest' | 'questline' | 'note'; id: number }
export type Repository = {
  id: number
  slug?: string
  clone_url?: string
  title: string
  kind: 'local' | 'github' | 'gitlab'
  url: string
  branch: string
  has_token: boolean
  bytes: number
  links: RepositoryLink[]
  last_commit_sha?: string
  last_commit_title?: string
  last_commit_author?: string
  last_commit_at?: string
  active_branch?: string
  branches_count?: number
  last_synced_at?: string
  last_sync_error?: string
}
export type RepositoryView = {
  limited?: boolean
  clone_url: string
  branch: string
  branches: string[]
  commits: { id: string; title: string; author: string; date: string }[]
  tree: {
    name: string
    path: string
    kind: string
    id: string
    last_commit?: { id: string; title: string; author: string; date: string }
  }[]
  selected_commit: string
  empty: boolean
  readme_name?: string
  readme_path?: string
}
type Catalog = { items: Repository[]; quota_bytes: number }
let catalog: Promise<Catalog> | undefined
const views = new Map<string, Promise<RepositoryView>>()
const entryViews = new Map<string, Promise<RepositoryView>>()
let generation = 0
let catalogUntil = 0
export function resetRepositorySession() {
  generation++
  catalog = undefined
  views.clear()
  entryViews.clear()
  repositoryRefs.labels = {}
}
export function invalidateRepository(id: number) {
  catalog = undefined
  for (const key of views.keys()) if (key.startsWith(`${id}:`)) views.delete(key)
  for (const key of entryViews.keys()) if (key.startsWith(`${id}:`)) entryViews.delete(key)
}
export function listRepositories() {
  if (!catalog || Date.now() > catalogUntil) {
    catalogUntil = Date.now() + 30_000
    const session = generation
    const pending = request<Catalog>('/api/repositories').then((result) => {
      if (session === generation)
        repositoryRefs.labels = Object.fromEntries(result.items.map((repo) => [`repo:${repo.id}`, repo.title]))
      return result
    })
    catalog = pending
    void pending.catch(() => {
      if (catalog === pending) catalog = undefined
    })
  }
  return catalog
}
async function changed<T>(operation: Promise<T>, id?: number): Promise<T> {
  const result = await operation
  catalog = undefined
  if (id !== undefined) invalidateRepository(id)
  return result
}
export const createRepository = (body: {
  title: string
  slug?: string
  kind: string
  url: string
  branch: string
  token: string
  owner?: RepositoryLink
}) => changed(request<{ id: number }>('/api/repositories', { method: 'POST', body: JSON.stringify(body) }))
export const updateRepository = (
  id: number,
  body: { url?: string; slug?: string; title?: string; branch?: string; token?: string }
) => changed(request(`/api/repositories/${id}`, { method: 'PATCH', body: JSON.stringify(body) }), id)
export const linkRepository = (id: number, owner: RepositoryLink) =>
  changed(request(`/api/repositories/${id}/links`, { method: 'POST', body: JSON.stringify(owner) }), id)
export const unlinkRepository = (id: number, owner: RepositoryLink) =>
  changed(request(`/api/repositories/${id}/links?kind=${owner.kind}&owner=${owner.id}`, { method: 'DELETE' }), id)
/** In-memory session cache: bounded, coalesced, never persisted to disk. */
export async function browseRepository(
  id: number,
  branch: string,
  path: string,
  signal?: AbortSignal,
  commit = '',
  refresh = false
) {
  if (refresh) invalidateRepository(id)
  const key = `${id}:${JSON.stringify([branch, path, commit])}`
  let pending = views.get(key)
  if (!pending) {
    pending = request<RepositoryView>(
      `/api/repositories/${id}/browse?branch=${encodeURIComponent(branch)}&path=${encodeURIComponent(path)}&commit=${encodeURIComponent(commit)}${refresh ? '&refresh=1' : ''}`
    )
    if (views.size >= 128) views.delete(views.keys().next().value!)
    views.set(key, pending)
    const current = pending
    void pending.catch(() => {
      if (views.get(key) === current) views.delete(key)
    })
  }
  // A departing consumer must not cancel a request another view is awaiting.
  const result = await pending
  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  return result
}

/**
 * The per-entry last-commit column is the slowest part of a remote browse (one provider call per
 * entry), so it travels separately: the tree renders from browseRepository, then this fills in the
 * times. Same shape as RepositoryView; only tree[].last_commit matters here.
 */
export async function browseRepositoryEntries(id: number, branch: string, path: string, commit = '', refresh = false) {
  if (refresh) invalidateRepository(id)
  const key = `${id}:${JSON.stringify([branch, path, commit])}`
  let pending = entryViews.get(key)
  if (!pending) {
    pending = request<RepositoryView>(
      `/api/repositories/${id}/browse?branch=${encodeURIComponent(branch)}&path=${encodeURIComponent(path)}&commit=${encodeURIComponent(commit)}&entries=1`
    )
    if (entryViews.size >= 128) entryViews.delete(entryViews.keys().next().value!)
    entryViews.set(key, pending)
    const current = pending
    void pending.catch(() => {
      if (entryViews.get(key) === current) entryViews.delete(key)
    })
  }
  return pending
}

export type PipelineJob = {
  id: number
  state: string
  runner_label: string
  exit_code?: number
  timed_out?: boolean
  progress_current?: number
  progress_total?: number
  log_tail?: string
  stdout?: string
  stderr?: string
  started_at?: string
  finished_at?: string
}

export type PipelineStep = {
  id: number
  title: string
  done: boolean
  progress_current: number
  progress_total: number
  run_on?: string
  run_status?: string
  job?: PipelineJob
}

export type PipelineQuest = {
  id: number
  title: string
  status: string
  pipeline_ref: string
  pipeline_tip: string
  created_at: string
  updated_at: string
  completed_at?: string
  steps: PipelineStep[]
}

export async function listRepositoryPipelines(id: number): Promise<{ items: PipelineQuest[] }> {
  return request<{ items: PipelineQuest[] }>(`/api/repositories/${id}/pipelines`)
}

export type RepositoryReadme = {
  path: string
  content: string
  truncated?: boolean
}

export async function fetchRepositoryReadme(
  id: number,
  branch: string,
  path: string,
  commit = '',
  signal?: AbortSignal
): Promise<RepositoryReadme> {
  const qs = `branch=${encodeURIComponent(branch)}&path=${encodeURIComponent(path)}&commit=${encodeURIComponent(commit)}`
  const res = await request<RepositoryReadme>(`/api/repositories/${id}/readme?${qs}`)
  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  return res
}
