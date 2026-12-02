import { request } from './http.ts'

export type LocalModelCatalog = {
  installed: { punct: string[]; lines: string[]; emphasis: string[] }
  selected: { punct: string; lines: string; emphasis: string }
}

export function getLocalModels() {
  return request<LocalModelCatalog>('/api/models')
}

export function saveLocalModels(body: LocalModelCatalog['selected']) {
  return request<LocalModelCatalog>('/api/models', { method: 'PUT', body: JSON.stringify(body) }, true)
}
