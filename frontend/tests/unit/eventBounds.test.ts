import { describe, expect, test } from 'bun:test'

import { eventBoundsIso, eventRangeError, pad2 } from '@/pages/calendar/model/eventBounds.ts'

describe('eventBounds', () => {
  test('pad2 pads single digits', () => {
    expect(pad2(4)).toBe('04')
    expect(pad2(12)).toBe('12')
  })

  test('eventRangeError validates date and time ordering', () => {
    expect(eventRangeError(true, '2026-12-25', '00', '00', '2026-12-24', '00', '00')).toBeTruthy()
    expect(eventRangeError(true, '2026-12-24', '00', '00', '2026-12-25', '00', '00')).toBe('')
    expect(eventRangeError(false, '2026-12-24', '14', '00', '2026-12-24', '13', '00')).toBeTruthy()
    expect(eventRangeError(false, '2026-12-24', '14', '00', '2026-12-24', '15', '00')).toBe('')
  })

  test('eventBoundsIso produces exact UTC ISO bounds for all-day, multi-day and timed events', () => {
    const allDay = eventBoundsIso(true, '2026-12-21', '00', '00', '2026-12-21', '00', '00')
    expect(allDay.start).toBe(new Date(2026, 11, 21, 0, 0, 0, 0).toISOString())
    expect(allDay.end).toBe(new Date(2026, 11, 22, 0, 0, 0, 0).toISOString())

    const multiDay = eventBoundsIso(true, '2026-03-01', '00', '00', '2026-03-03', '00', '00')
    expect(multiDay.start).toBe(new Date(2026, 2, 1, 0, 0, 0, 0).toISOString())
    expect(multiDay.end).toBe(new Date(2026, 2, 4, 0, 0, 0, 0).toISOString())

    const timed = eventBoundsIso(false, '2026-08-10', '09', '30', '2026-08-10', '11', '45')
    expect(timed.start).toBe(new Date(2026, 7, 10, 9, 30, 0, 0).toISOString())
    expect(timed.end).toBe(new Date(2026, 7, 10, 11, 45, 0, 0).toISOString())
  })
})
