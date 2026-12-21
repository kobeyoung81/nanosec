// The workbench partition shares the status list and the empty state key with
// the management page (AC-17). No DOM here, so the wiring is pinned against
// the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TodoPartition.tsx', import.meta.url)), 'utf8')

describe('workbench todo partition', () => {
  it('uses the shared status list and empty key', () => {
    expect(source).toContain("import { LIST_STATUS_FILTERS } from '../../lib/todoStatus'")
    expect(source).toContain('LIST_STATUS_FILTERS.map')
    expect(source).toContain("listEmptyKey(conditions.view, conditions.state, 'exclude')")
    expect(source).not.toContain('const STATUSES')
  })
})
