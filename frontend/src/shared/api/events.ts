import { request } from './http.ts'
import type { EventRead, EventTemplateRead } from './journal.gen'

export function listEvents() {
  return request<EventRead[]>('/api/calendar/events')
}

export function createEvent(payload: object) {
  return request<EventRead>('/api/calendar/events', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export function updateEvent(id: number, payload: object) {
  return request<EventRead>(`/api/calendar/events/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(payload),
  })
}

export function deleteEvent(id: number) {
  return request(`/api/calendar/events/${id}`, { method: 'DELETE' })
}

export function listEventTemplates() {
  return request<EventTemplateRead[]>('/api/calendar/event-templates')
}

export function createEventTemplate(payload: object) {
  return request<EventTemplateRead>('/api/calendar/event-templates', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export function updateEventTemplate(id: number, payload: object) {
  return request<EventTemplateRead>(`/api/calendar/event-templates/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(payload),
  })
}

export function deleteEventTemplate(id: number) {
  return request(`/api/calendar/event-templates/${id}`, { method: 'DELETE' })
}

export function listEventTemplateEvents(id: number) {
  return request<EventRead[]>(`/api/calendar/event-templates/${id}/events`)
}

export function materializeEventTemplate(templateId: number, occurrenceDate: string, cancelled = false) {
  return request<EventRead>(`/api/calendar/event-templates/${templateId}/materialize`, {
    method: 'POST',
    body: JSON.stringify({ occurrence_date: occurrenceDate, cancelled }),
  })
}

export function questToEvent(id: number) {
  return request<EventRead>(`/api/quests/${id}/to-event`, { method: 'POST' })
}

async function uploadEventImage(url: string, file: File | Blob, extra?: Record<string, string>) {
  const body = new FormData()
  body.append('file', file)
  if (extra) {
    for (const [k, v] of Object.entries(extra)) body.append(k, v)
  }
  const res = await fetch(url, { method: 'POST', body })
  const text = await res.text()
  let data = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      throw new Error(res.ok ? `Ответ не JSON` : `HTTP ${res.status}`)
    }
  }
  if (!res.ok) {
    const detail = data?.detail ?? res.statusText
    throw new Error(typeof detail === 'string' ? detail : JSON.stringify(detail))
  }
  return data as EventRead
}

/** Upload a custom event image (not added to the built-in SVG pool). */
export function uploadEventIcon(id: number, file: File | Blob) {
  return uploadEventImage(`/api/calendar/events/${id}/icon`, file)
}

export function clearEventIcon(id: number) {
  return request<EventRead>(`/api/calendar/events/${id}/icon`, { method: 'DELETE' })
}
