// The statistics page reconciles its total with the default list on screen
// (AC-11). No DOM here, so the wiring is pinned against the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoStats.tsx', import.meta.url)), 'utf8')

describe('todo stats difference line', () => {
  it('renders the default-list difference from statsExclusions', () => {
    expect(source).toContain('statsExclusions')
    expect(source).toContain("t('bu.todo.stat.defaultDiff'")
    expect(source).toContain("onOpenList('include')")
    expect(source).toMatch(/default:\s*exclusions\.defaultList/)
  })
})
