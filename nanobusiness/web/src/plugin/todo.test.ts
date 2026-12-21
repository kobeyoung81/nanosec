// The management page shares the status list, shows the statistics-total
// notice and passes the default-hidden empty key (AC-12/19). No DOM here, so
// the wiring is pinned against the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./todo.tsx', import.meta.url)), 'utf8')

describe('todo page wiring', () => {
  it('uses the shared status list, full notice and emptyKey', () => {
    expect(source).toContain('LIST_STATUS_FILTERS.map')
    expect(source).toContain("t('bu.todo.filter.fullNotice')")
    expect(source).toContain("filter.archived === 'include'")
    expect(source).toContain("listEmptyKey('default', filter.status, filter.archived)")
    expect(source).toContain('statsFilter()')
    expect(source).not.toContain("['triaged', 'schedulable', 'deferred', 'declined', 'merged', 'delivering', 'done'].map")
  })
})
