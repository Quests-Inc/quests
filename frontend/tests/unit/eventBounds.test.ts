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

  test('eventBoundsIso produces non-empty UTC ISO bounds', () => {
    const allDay = eventBoundsIso(true, '2026-12-21', '00', '00', '2026-12-21', '00', '00')
    expect(allDay.start).toBeTruthy()
    expect(allDay.end).toBeTruthy()
    expect(new Date(allDay.end!).getTime() - new Date(allDay.start!).getTime()).toBe(86_400_000)
  })
})
