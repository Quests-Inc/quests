import { expect, test } from 'bun:test'

import {
  directedScrollTarget,
  middleSourceOffset,
  syncAnchorFraction,
  followScrollPosition,
  sourceLineAnchors,
} from '../../src/shared/lib/syncNoteColumns.ts'

test('middle follows the containing visual line and clamps at both ends', () => {
  const lines = [
    { y: 12, offset: 0 },
    { y: 32, offset: 80 },
    { y: 52, offset: 140 },
  ]
  expect(middleSourceOffset(lines, -10)).toBe(0)
  expect(middleSourceOffset(lines, 32)).toBe(80)
  expect(middleSourceOffset(lines, 49)).toBe(80)
  expect(middleSourceOffset(lines, 500)).toBe(140)
  expect(middleSourceOffset([], 100)).toBe(0)
})

test('sync anchor moves smoothly from top through center to bottom', () => {
  expect(syncAnchorFraction(0, 2000, 500)).toBe(0)
  expect(syncAnchorFraction(250, 2000, 500)).toBe(0.25)
  expect(syncAnchorFraction(1000, 1000, 500)).toBe(0.5)
  expect(syncAnchorFraction(2000, 250, 500)).toBe(0.75)
  expect(syncAnchorFraction(2000, 0, 500)).toBe(1)
})

test('smooth scroll speed is proportional to distance and independent of frame rate', () => {
  const near = followScrollPosition(0, 100, 16)
  const far = followScrollPosition(0, 400, 16)
  expect(far).toBeCloseTo(near * 4)
  expect(followScrollPosition(near, 100, 16)).toBeCloseTo(followScrollPosition(0, 100, 32))
  expect(followScrollPosition(100, 0, 16)).toBeGreaterThan(0)
  expect(followScrollPosition(100, 0, 16)).toBeLessThan(100)
})

test('reference shifts continuously between neighbouring visual lines', () => {
  const lines = [
    { y: 10, offset: 0 },
    { y: 30, offset: 40 },
    { y: 50, offset: 80 },
  ]
  expect(sourceLineAnchors(lines, 15).fraction).toBe(0.25)
  expect(sourceLineAnchors(lines, 25).fraction).toBe(0.75)
  expect(sourceLineAnchors(lines, 30)).toMatchObject({ before: lines[1], after: lines[2], fraction: 0 })
  const position = (y: number) => {
    const a = sourceLineAnchors(lines, y)
    return a.before.offset + (a.after.offset - a.before.offset) * a.fraction
  }
  expect(position(29)).toBeCloseTo(38)
  expect(position(31)).toBeCloseTo(42)
})

test('closed-block plateau never reverses the preview during a directional pass', () => {
  let anchor = null as { source: number; target: number } | null
  const result = [
    [745, 718],
    [806, 681],
    [869, 674],
    [930, 722],
  ].map(([source, target]) => {
    anchor = directedScrollTarget(anchor, source, target)
    return anchor.target
  })
  expect(result).toEqual([718, 718, 718, 722])
  anchor = directedScrollTarget(anchor, 869, 700)
  expect(anchor.target).toBe(700)
  anchor = directedScrollTarget(anchor, 806, 710)
  expect(anchor.target).toBe(700)
  expect(directedScrollTarget(null, 806, 710).target).toBe(710) // layout/toggle resets
})
