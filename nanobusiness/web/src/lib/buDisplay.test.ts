// The three reading helpers every read-only page leans on: a name leads and
// the id backs it up. A blank name has to fall back, a missing task has to
// keep the transition legible and `$end` has to stay literal.

import { describe, expect, it } from 'vitest'
import { labelOf, runFlowLabel, taskLabel } from './buDisplay'

describe('labelOf falls back to id', () => {
  it('prefers the name, trims it, and falls back when it is blank', () => {
    expect(labelOf('交付流程', 'wf1')).toBe('交付流程')
    expect(labelOf('  交付流程  ', 'wf1')).toBe('交付流程')
    expect(labelOf('', 'wf1')).toBe('wf1')
    expect(labelOf('  ', 'x')).toBe('x')
    expect(labelOf(null, 'wf1')).toBe('wf1')
    expect(labelOf(undefined, 'wf1')).toBe('wf1')
    expect(labelOf('', '')).toBe('')
    expect(labelOf(null, null)).toBe('')
  })
})

describe('taskLabel resolves title, falls back to id, keeps $end', () => {
  const tasks = [
    { id: 'a', title: 'A1 采集' },
    { id: 'b', title: '' },
    { id: 'c' },
  ]

  it('resolves a known id to its name and an unnamed task to its id', () => {
    expect(taskLabel(tasks, 'a')).toBe('A1 采集')
    expect(taskLabel(tasks, 'b')).toBe('b')
    expect(taskLabel(tasks, 'c')).toBe('c')
  })

  it('keeps $end literal and prints an em dash for a missing id', () => {
    expect(taskLabel(tasks, '$end')).toBe('$end')
    expect(taskLabel(tasks, undefined)).toBe('—')
    expect(taskLabel(tasks, null)).toBe('—')
    expect(taskLabel(tasks, '')).toBe('—')
  })

  it('returns an unknown id unchanged', () => {
    expect(taskLabel(tasks, 'zz')).toBe('zz')
  })
})

describe('runFlowLabel falls back to workflow id', () => {
  it('prefers the run workflow name and falls back to the flow id', () => {
    expect(runFlowLabel({ workflowName: '交付流程', flow: 'prd_delivery' })).toBe('交付流程')
    expect(runFlowLabel({ workflowName: '', flow: 'prd_delivery' })).toBe('prd_delivery')
    expect(runFlowLabel({ workflowName: '   ', flow: 'prd_delivery' })).toBe('prd_delivery')
    expect(runFlowLabel({ flow: 'prd_delivery' })).toBe('prd_delivery')
    expect(runFlowLabel({ workflowName: '交付流程' })).toBe('交付流程')
  })
})
