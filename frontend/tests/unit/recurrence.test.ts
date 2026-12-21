import { describe, expect, test } from 'bun:test'

import { buildRecurrence, parseRecurrence, recurrenceLabel } from '@/shared/lib/recurrence.ts'

describe('recurrence helpers', () => {
  test('round-trips standard RRULE frequencies', () => {
    expect(buildRecurrence({ freq: 'daily' })).toBe('FREQ=DAILY')
    expect(buildRecurrence({ freq: 'weekly', weekdays: [0, 2, 4] })).toBe('FREQ=WEEKLY;BYDAY=MO,WE,FR')
    expect(buildRecurrence({ freq: 'monthly', monthdays: [-1] })).toBe('FREQ=MONTHLY;BYMONTHDAY=-1')
    expect(buildRecurrence({ freq: 'yearly', until: '2028-12-31' })).toBe('FREQ=YEARLY;UNTIL=20281231')
  })

  test('round-trips shift cycle rules', () => {
    const raw = buildRecurrence({ freq: 'cycle', interval: 4, cycleDays: [2, 1], until: '2027-01-01' })
    expect(raw).toBe('FREQ=CYCLE;INTERVAL=4;BYCYCLEDAY=1,2;UNTIL=20270101')
    const parsed = parseRecurrence(raw)
    expect(parsed.freq).toBe('cycle')
    expect(parsed.interval).toBe(4)
    expect(parsed.cycleDays).toEqual([1, 2])
    expect(parsed.until).toBe('2027-01-01')
  })

  test('formats human labels', () => {
    expect(recurrenceLabel('FREQ=DAILY')).toBe('каждый день')
    expect(recurrenceLabel('FREQ=WEEKLY;BYDAY=MO,FR')).toBe('каждую неделю (пн, пт)')
    expect(recurrenceLabel('FREQ=MONTHLY;BYMONTHDAY=-1')).toBe('каждый месяц (посл. день)')
    expect(recurrenceLabel('FREQ=YEARLY;UNTIL=20281231')).toBe('каждый год · до 2028-12-31')
  })
})
