export type RecurrenceFreq = 'none' | 'daily' | 'weekly' | 'monthly' | 'yearly' | 'cycle'

export type ParsedRecurrence = {
  freq: RecurrenceFreq
  interval: number
  /** 0 = MO .. 6 = SU */
  weekdays: number[]
  /** 1..31 or -1 for last day of month */
  monthdays: number[]
  cycleDays: number[]
  /** YYYY-MM-DD */
  until: string
  /** Original string if not cleanly representable in the compact picker. */
  raw: string
  custom: boolean
}

const WD_CODES = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'] as const
const WD_LABELS = ['пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'вс'] as const

function parseKV(raw: string): Record<string, string> {
  const out: Record<string, string> = {}
  const cleaned = raw.trim().replace(/^RRULE:/i, '')
  for (const part of cleaned.split(';')) {
    const eq = part.indexOf('=')
    if (eq < 0) continue
    out[part.slice(0, eq).trim().toUpperCase()] = part.slice(eq + 1).trim()
  }
  return out
}

function parseUntilDate(raw?: string): string {
  if (!raw) return ''
  const m = /^(\d{4})(\d{2})(\d{2})/.exec(raw.trim())
  if (m) return `${m[1]}-${m[2]}-${m[3]}`
  const iso = /^(\d{4}-\d{2}-\d{2})/.exec(raw.trim())
  return iso ? iso[1] : ''
}

export function parseRecurrence(raw?: string | null): ParsedRecurrence {
  const text = (raw || '').trim()
  const base: ParsedRecurrence = {
    freq: 'none',
    interval: 1,
    weekdays: [],
    monthdays: [],
    cycleDays: [1, 2],
    until: '',
    raw: text,
    custom: false,
  }
  if (!text) return base
  const kv = parseKV(text)
  const f = (kv.FREQ || '').toUpperCase()
  const interval = Math.max(1, Number.parseInt(kv.INTERVAL || '1', 10) || 1)
  const until = parseUntilDate(kv.UNTIL)

  if (f === 'DAILY') return { ...base, freq: 'daily', interval, until }
  if (f === 'WEEKLY') {
    const weekdays = (kv.BYDAY || '')
      .split(',')
      .map((c) => WD_CODES.indexOf(c.trim().toUpperCase() as (typeof WD_CODES)[number]))
      .filter((n) => n >= 0)
    return { ...base, freq: 'weekly', interval, weekdays, until }
  }
  if (f === 'MONTHLY') {
    const monthdays = (kv.BYMONTHDAY || '')
      .split(',')
      .map((s) => Number.parseInt(s.trim(), 10))
      .filter((n) => !Number.isNaN(n) && (n === -1 || (n >= 1 && n <= 31)))
    return { ...base, freq: 'monthly', interval, monthdays, until }
  }
  if (f === 'YEARLY') return { ...base, freq: 'yearly', interval, until }
  if (f === 'CYCLE') {
    const cycleDays = (kv.BYCYCLEDAY || kv['X-DAYS'] || '')
      .split(',')
      .map((s) => Number.parseInt(s.trim(), 10))
      .filter((n) => !Number.isNaN(n) && n >= 1 && n <= interval)
    return {
      ...base,
      freq: 'cycle',
      interval: Math.max(1, Math.min(366, interval)),
      cycleDays: cycleDays.length ? cycleDays : [1],
      until,
    }
  }
  return { ...base, custom: true }
}

export function buildRecurrence(opts: {
  freq: RecurrenceFreq
  interval?: number
  weekdays?: number[]
  monthdays?: number[]
  cycleDays?: number[]
  until?: string
  raw?: string
}): string {
  if (opts.freq === 'none') return ''
  const parts: string[] = []
  const interval = Math.max(1, Math.round(opts.interval ?? 1))

  if (opts.freq === 'daily') {
    parts.push('FREQ=DAILY')
    if (interval > 1) parts.push(`INTERVAL=${interval}`)
  } else if (opts.freq === 'weekly') {
    parts.push('FREQ=WEEKLY')
    if (interval > 1) parts.push(`INTERVAL=${interval}`)
    const days = [...new Set(opts.weekdays ?? [])]
      .filter((d) => d >= 0 && d <= 6)
      .sort((a, b) => a - b)
      .map((d) => WD_CODES[d])
    if (days.length) parts.push(`BYDAY=${days.join(',')}`)
  } else if (opts.freq === 'monthly') {
    parts.push('FREQ=MONTHLY')
    if (interval > 1) parts.push(`INTERVAL=${interval}`)
    const days = [...new Set(opts.monthdays ?? [])].filter((d) => d === -1 || (d >= 1 && d <= 31))
    if (days.length) parts.push(`BYMONTHDAY=${days.join(',')}`)
  } else if (opts.freq === 'yearly') {
    parts.push('FREQ=YEARLY')
    if (interval > 1) parts.push(`INTERVAL=${interval}`)
  } else if (opts.freq === 'cycle') {
    const len = Math.max(1, Math.min(366, interval))
    const days = [...new Set(opts.cycleDays ?? [1])].filter((d) => d >= 1 && d <= len).sort((a, b) => a - b)
    parts.push(`FREQ=CYCLE`, `INTERVAL=${len}`, `BYCYCLEDAY=${(days.length ? days : [1]).join(',')}`)
  } else if (opts.raw) {
    return opts.raw
  }

  const until = (opts.until || '').trim()
  if (/^\d{4}-\d{2}-\d{2}$/.test(until)) {
    parts.push(`UNTIL=${until.replaceAll('-', '')}`)
  }
  return parts.join(';')
}

export function recurrenceLabel(raw?: string | null): string {
  const p = parseRecurrence(raw)
  if (p.freq === 'none' && !p.custom) return ''
  if (p.custom) return p.raw
  let base = ''
  if (p.freq === 'daily') base = p.interval > 1 ? `каждые ${p.interval} дн.` : 'каждый день'
  else if (p.freq === 'weekly') {
    const prefix = p.interval > 1 ? `каждые ${p.interval} нед.` : 'каждую неделю'
    base = p.weekdays.length ? `${prefix} (${p.weekdays.map((d) => WD_LABELS[d]).join(', ')})` : prefix
  } else if (p.freq === 'monthly') {
    const prefix = p.interval > 1 ? `каждые ${p.interval} мес.` : 'каждый месяц'
    const labels = p.monthdays.map((d) => (d === -1 ? 'посл. день' : `${d}`))
    base = labels.length ? `${prefix} (${labels.join(', ')})` : prefix
  } else if (p.freq === 'yearly') base = p.interval > 1 ? `каждые ${p.interval} г.` : 'каждый год'
  else if (p.freq === 'cycle') base = `цикл ${p.interval} дн. (${p.cycleDays.join(', ')})`
  return p.until ? `${base} · до ${p.until}` : base
}
