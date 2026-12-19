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

  it('opens an instance on the task list, not on a task', () => {
    // AC-44: the first thing the right column shows is the instance's tasks.
    // An auto-selection effect (setSelectedTask(current?.id)) removes that
    // state; a task that disappears may still clear the selection.
    expect(source).not.toContain('setSelectedTask(current?.id')
    expect(source).not.toMatch(/disabled=\{!actionable\}/)
    expect(source).toContain("onBack={() => setSelectedTask('')}")
  })

  it('renders each detail pane child unconditionally', () => {
    // A `{state.partition === 'run' ? runDetail : null}` inside the wrapper
    // would keep the hidden class and still unmount the child, which is the
    // defect this batch fixed (review N4).
    for (const [attr, child] of [
      ['data-partition-detail="todo"', '{todoDetail}'],
      ['data-partition-detail="run"', '{runDetail}'],
    ]) {
      const start = source.indexOf(attr)
      const openEnd = source.indexOf('>', source.indexOf('className', start))
      const close = source.indexOf('</div>', openEnd)
      expect(source.slice(openEnd + 1, close).trim()).toBe(child)
    }
  })
})

describe('stalled badge and last activity wiring', () => {
  it('labels stalled task chips/rows with the stalled state key and shows last activity when present', () => {
    expect(source).toContain('taskStateLabel(task.state, task.stalled)')
    expect(source).toContain('data-run-last-activity')
    expect(source).toContain("t('bu.task.lastActivity')")
    expect(source).not.toContain('bu.taskState.${task.state}')
  })
})
