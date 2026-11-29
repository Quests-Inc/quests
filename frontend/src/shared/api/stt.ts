import { request } from './http.ts'

export type SttConfig = { base_url: string; model: string; has_key: boolean; enabled: boolean; language: string }

export function getStt() {
  return request<SttConfig>('/api/stt')
}

export function saveStt(body: { base_url: string; model: string; language: string; api_key?: string }) {
  return request<SttConfig>('/api/stt', { method: 'PUT', body: JSON.stringify(body) })
}

/** The server pings the recognizer with the stored key: "Проверить" answers with facts. */
export async function checkStt() {
  const data = await request<{ ok: boolean; detail: string }>('/api/stt/check', { method: 'POST' })
  if (!data?.ok) throw new Error(data?.detail || 'не отвечает')
  return data.detail
}

async function readJson(
  res: Response
): Promise<{ detail?: string; error?: { message?: string }; text?: string } | null> {
  return res.json().catch((): null => null)
}

/** Recognize a stored recording: the draft lands on the attachment card, never in the note text. */
export async function transcribeAttachment(id: number) {
  const res = await fetch(`/api/attachments/${id}/transcribe`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'X-Quests-Source': 'web' },
  })
  const data = await readJson(res)
  if (!res.ok) throw new Error(data?.detail || data?.error?.message || `STT HTTP ${res.status}`)
  return String(data?.text || '').trim()
}

/** The draft became the note's own text: stop keeping (and indexing) a copy. */
export async function clearTranscript(id: number) {
  await request(`/api/attachments/${id}/transcript`, { method: 'DELETE' })
}

/** HEAD the audio route with a session cache: only old notes (plain image syntax) still need it. */
const audioKind = new Map<string, boolean>()

export async function attachmentIsAudio(id: string) {
  const known = audioKind.get(id)
  if (known != null) return known
  const head = await fetch(`/api/attachments/${id}/audio`, { method: 'HEAD', credentials: 'same-origin' })
  const is = head.ok && (head.headers.get('content-type') || '').startsWith('audio/')
  audioKind.set(id, is)
  return is
}

/** An attachment upload finished (or a transcript moved into text): the cached verdict may flip. */
export function forgetAudioKind(id: number | string) {
  audioKind.delete(String(id))
}
