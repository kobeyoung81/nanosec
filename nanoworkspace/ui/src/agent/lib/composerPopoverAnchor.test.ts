import { describe, expect, it } from 'vitest'
import { anchorFor } from './composerPopoverAnchor'

// The numbers below are the real ones measured on the dev site (probe.json):
// desktop 1440x900 with the CPU button at x=977..1013 / y=823..859, phone
// 390x844 with the same button at x=297..333 / y=743..779.
describe('anchorFor', () => {
  it('opens above the trigger, right-aligned on desktop', () => {
    const pos = anchorFor(
      { top: 823, left: 977, right: 1013, bottom: 859 },
      314,
      { width: 1440, height: 900 },
      'right',
    )
    expect(pos).toEqual({ left: 699, bottom: 81 })
  })

  it('clamps a wide panel on a phone instead of running off the left edge', () => {
    const pos = anchorFor(
      { top: 743, left: 297, right: 333, bottom: 779 },
      314,
      { width: 390, height: 844 },
      'right',
    )
    // Unclamped it would be 333 - 314 = 19, which is inside the 8px margin, so
    // the result is the margin itself rather than a negative offset.
    expect(pos.left).toBe(19)
    expect(pos.left).toBeGreaterThanOrEqual(8)
    expect(pos.bottom).toBe(105)
  })

  it('aligns left for the instructions menu', () => {
    const pos = anchorFor(
      { top: 823, left: 889, right: 925, bottom: 859 },
      160,
      { width: 1440, height: 900 },
      'left',
    )
    expect(pos.left).toBe(889)
  })

  it('clamps to the right edge when the panel would overflow', () => {
    const pos = anchorFor(
      { top: 823, left: 1380, right: 1416, bottom: 859 },
      314,
      { width: 1440, height: 900 },
      'left',
    )
    expect(pos.left).toBe(1440 - 314 - 8)
  })

  it('never leaves the panel outside a very narrow viewport', () => {
    const pos = anchorFor(
      { top: 700, left: 10, right: 46, bottom: 736 },
      360,
      { width: 390, height: 844 },
      'right',
    )
    expect(pos.left).toBe(8)
  })
})
