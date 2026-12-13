// The two partitions stay mounted; only their visibility changes.
//
// AC-57/NFR-2 count the requests a partition switch causes. A ternary that
// unmounts the inactive pane remounts TaskDetail (and its useBuResource) on
// every switch, which made a 10-switch run cost 10 task reads. The contract is
// structural, so it is pinned against the panel source (review B1 of round 4).

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./panels.tsx', import.meta.url)), 'utf8')

describe('workbench partition mounting', () => {
  it('mounts both list panes and both detail panes', () => {
    for (const marker of ['data-partition-pane="todo"', 'data-partition-pane="run"', 'data-partition-detail="todo"', 'data-partition-detail="run"']) {
      expect(source).toContain(marker)
    }
  })

  it('hides the inactive pane instead of unmounting it', () => {
    // `hidden` (display:none) keeps children mounted and out of the tab order.
    expect(source).toMatch(/data-partition-detail="run"\s*\n\s*className=\{[^}]*'hidden'/)
    expect(source).not.toMatch(/\?\s*todoDetail\s*:\s*runDetail/)
  })
})
