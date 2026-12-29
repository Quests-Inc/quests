import { request } from './http.ts'

export type LocalModelCatalog = {
  installed: { punct: string[]; lines: string[]; emphasis: string[] }
  selected: { punct: string; lines: string; emphasis: string }
  managed_by?: string
}

export function getLocalModels() {
  return request<LocalModelCatalog>('/api/models')
}
