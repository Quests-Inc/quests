import { localInputToUtcIso, parseApiDate, toLocalInputValue } from '@/shared/lib/time.ts'

export function pad2(n: number) {
  return String(n).padStart(2, '0')
}

export function todayDateStr() {
  const d = new Date()
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}

export function isoParts(iso: string | undefined) {
  const local = toLocalInputValue(iso)
  if (!local.includes('T')) return { date: '', hour: '00', minute: '00' }
  const [date, t] = local.split('T')
  const [hour = '00', minute = '00'] = (t || '').slice(0, 5).split(':')
  return { date, hour, minute }
}

/** Inclusive last day of an all-day interval stored as [start, next midnight). */
export function inclusiveEndDate(iso: string) {
  const d = parseApiDate(iso)
  if (!d) return ''
  if (d.getHours() === 0 && d.getMinutes() === 0) d.setDate(d.getDate() - 1)
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}

export function eventRangeError(
  allDay: boolean,
  startDate: string,
  startHour: string,
  startMinute: string,
  endDate: string,
  endHour: string,
  endMinute: string
) {
  if (!startDate || !endDate) return ''
  if (endDate < startDate) return 'Конец не может быть раньше начала'
  if (!allDay && endDate === startDate) {
    const s = Number(startHour) * 60 + Number(startMinute)
    const e = Number(endHour) * 60 + Number(endMinute)
    if (e < s) return 'Время конца не может быть раньше времени начала'
  }
  return ''
}

export function eventBoundsIso(
  allDay: boolean,
  startDate: string,
  startHour: string,
  startMinute: string,
  endDate: string,
  endHour: string,
  endMinute: string
) {
  if (allDay) {
    const start = localInputToUtcIso(`${startDate}T00:00`)
    const endDay = new Date(`${endDate}T00:00`)
    endDay.setDate(endDay.getDate() + 1)
    const end = localInputToUtcIso(
      `${endDay.getFullYear()}-${pad2(endDay.getMonth() + 1)}-${pad2(endDay.getDate())}T00:00`
    )
    return { start, end }
  }
  return {
    start: localInputToUtcIso(`${startDate}T${startHour}:${startMinute}`),
    end: localInputToUtcIso(`${endDate}T${endHour}:${endMinute}`),
  }
}
