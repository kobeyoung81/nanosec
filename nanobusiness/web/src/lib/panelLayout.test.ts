import { describe, expect, it } from 'vitest'

import {
  clampSplitWidth,
  maxSplit,
  parseSplitWidth,
  readSplitWidth,
  splitFromDrag,
  splitFromKey,
  writeSplitWidth,
} from './panelLayout'

describe('maxSplit', () => {
  it('keeps at least a quarter and at most half of the container', () => {
    expect(maxSplit(1280)).toBe(640)
    expect(maxSplit(400)).toBe(220)
    expect(maxSplit(560)).toBe(280)
    expect(maxSplit(0)).toBe(220)
  })
})

describe('clampSplitWidth', () => {
  it('clamps to 220 and to half the container', () => {
    expect(clampSplitWidth(280, 1280)).toBe(280)
    expect(clampSplitWidth(220, 1280)).toBe(220)
    expect(clampSplitWidth(640, 1280)).toBe(640)
    expect(clampSplitWidth(999, 1280)).toBe(640)
    expect(clampSplitWidth(280, 400)).toBe(220)
    expect(clampSplitWidth(280, 560)).toBe(280)
    expect(clampSplitWidth(-50, 1280)).toBe(220)
    expect(clampSplitWidth(Number.NaN, 1280)).toBe(280)
  })
})

describe('splitFromDrag', () => {
  it('adds the pointer delta and clamps', () => {
    expect(splitFromDrag(280, 500, 620, 1280)).toBe(400)
    expect(splitFromDrag(280, 500, 0, 1280)).toBe(220)
    expect(splitFromDrag(280, 0, 1000, 1280)).toBe(640)
  })
})

describe('splitFromKey', () => {
  it('steps by 16 and jumps to the bounds', () => {
    expect(splitFromKey(splitFromKey(280, 'ArrowRight', 1280), 'ArrowRight', 1280)).toBe(312)
    expect(splitFromKey(280, 'Home', 1280)).toBe(220)
    expect(splitFromKey(280, 'End', 1280)).toBe(640)
    expect(splitFromKey(280, 'Enter', 1280)).toBe(280)
  })
})

describe('parseSplitWidth', () => {
  it('reads a stored width, treating junk as the default', () => {
    expect(parseSplitWidth('320')).toBe(320)
    expect(parseSplitWidth('abc')).toBe(280)
    expect(parseSplitWidth('9999')).toBe(280)
    expect(parseSplitWidth('100')).toBe(220)
    expect(parseSplitWidth(null)).toBe(280)
    expect(parseSplitWidth('  ')).toBe(280)
  })
})

describe('readSplitWidth / writeSplitWidth', () => {
  it('reads through a storage that can answer', () => {
    expect(readSplitWidth({ getItem: () => '320' })).toBe(320)
  })

  it('falls back to the default when reading throws', () => {
    expect(readSplitWidth({
      getItem: () => { throw new Error('denied') },
    })).toBe(280)
  })

  it('swallows a write failure', () => {
    expect(() => writeSplitWidth(320, {
      setItem: () => { throw new Error('quota') },
    })).not.toThrow()
  })
})
