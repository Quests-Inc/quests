import type { LLMView } from './assistant.gen'
import { request } from './http.ts'

/** Free text → LLM action batch → dry-run preview (no writes). */
export function previewActionBatch(text: string, { noClarify = false } = {}) {
  return request('/api/llm/actions/preview', {
    method: 'POST',
    body: JSON.stringify({ text, no_clarify: noClarify }),
  })
}

/** Execute a batch previously returned by previewActionBatch() as-is (no re-generation). */
export function applyActionBatch(batch: object) {
  return request('/api/llm/actions/apply', {
    method: 'POST',
    body: JSON.stringify({ batch }),
  })
}

/** The account's assistant provider/key state (the key itself never comes back, only a hint). */
export function getMyLLM() {
  return request<LLMView>('/api/me/llm')
}

/** Save provider, address, model and (when typed) the key onto the commands role. An empty `api_key` keeps the stored one. */
export function saveMyLLM(form: FormData | object) {
  return request('/api/me/llm', { method: 'PUT', body: JSON.stringify(form) })
}

export function deleteMyLLM() {
  return request('/api/me/llm', { method: 'DELETE' })
}

/** Add an agent. It stays unassigned until a role points at it. */
export function createLLMAgent(form: object) {
  return request<LLMView>('/api/me/llm/agents', { method: 'POST', body: JSON.stringify(form) })
}

export function updateLLMAgent(id: number, form: object) {
  return request<LLMView>(`/api/me/llm/agents/${id}`, { method: 'PUT', body: JSON.stringify(form) })
}

export function deleteLLMAgent(id: number) {
  return request<LLMView>(`/api/me/llm/agents/${id}`, { method: 'DELETE' })
}

/** Assign a role (`actions` or `text`). `agent_id` 0 clears it. */
export function setLLMRole(role: string, agentId: number) {
  return request<LLMView>('/api/me/llm/roles', { method: 'PUT', body: JSON.stringify({ role, agent_id: agentId }) })
}

/** Does this provider/key answer? Uses the typed key, else the stored one. */
export function testMyLLM(form: FormData | object) {
  return request('/api/me/llm/test', { method: 'POST', body: JSON.stringify(form) })
}

export function summarizeSelection(text: string) {
  return request<{ text: string }>('/api/llm/text/summarize', { method: 'POST', body: JSON.stringify({ text }) })
}

export function extractFacts(text: string) {
  return request<{ text: string }>('/api/llm/text/facts', { method: 'POST', body: JSON.stringify({ text }) })
}

export function continuePhrase(text: string, words: number) {
  return request<{ text: string }>('/api/llm/text/continue', { method: 'POST', body: JSON.stringify({ text, words }) })
}

/** Local line classifier: headings and list items, words unchanged. */
export function labelLines(text: string) {
  return request<{ text: string; headings: number; items: number }>('/api/llm/text/labels', {
    method: 'POST',
    body: JSON.stringify({ text }),
  })
}

/** Local word classifier: wraps likely keywords in **. */
export function emphasizeWords(text: string) {
  return request<{ text: string; spans: number }>('/api/llm/text/emphasis', {
    method: 'POST',
    body: JSON.stringify({ text }),
  })
}

/** Shape heuristic: wraps paths, addresses, filenames and identifiers in backticks. */
export function tickCode(text: string) {
  return request<{ text: string; spans: number }>('/api/llm/text/ticks', {
    method: 'POST',
    body: JSON.stringify({ text }),
  })
}

// --- two-factor sign-in (the account's own, session only) ---
