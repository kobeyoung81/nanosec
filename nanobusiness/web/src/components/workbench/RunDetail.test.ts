import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./RunDetail.tsx', import.meta.url)), 'utf8')
const list = readFileSync(fileURLToPath(new URL('./RunTaskList.tsx', import.meta.url)), 'utf8')

describe('workbench run detail', () => {
  it('sections come in title, status, fields, tasks order', () => {
    const order = [
      'data-run-title',
      'data-run-statusbar',
      'data-run-fields',
      '<RunTaskList',
      'data-run-task-detail',
    ].map((marker) => source.indexOf(marker))
    for (const at of order) expect(at).toBeGreaterThan(-1)
    expect([...order].sort((a, b) => a - b)).toEqual(order)
    expect(source).toContain('{run.done ?? 0}/{run.total ?? 0}')
    expect((source.match(/data-run-field=/g) ?? []).length).toBeGreaterThanOrEqual(2)
    // The task list marker lives on the shared list itself (L-17).
    expect(list).toContain('<ul data-run-tasks=""')
  })

  it('history runs render the same sections', () => {
    expect(source).not.toContain('{isHistory(run.state) ?')
    expect(source).not.toContain('data-run-history')
    // Only the bottom stage strip is gated on a live run.
    const stripAt = source.indexOf('<StageStrip')
    expect(stripAt).toBeGreaterThan(-1)
    const before = source.slice(0, stripAt)
    expect(before).toContain('!isHistory(run.state)')
    expect((source.match(/isHistory\(/g) ?? []).length).toBe(2)
  })

  it('field labels are unconditional and identical', () => {
    for (const field of ['started', 'ended', 'currentTask', 'lastActivity']) {
      expect(source, field).toContain(`data-run-field="${field}"`)
    }
    expect(source).toContain("t('bu.panel.run.field.started')")
    expect(source).toContain("t('bu.panel.run.field.ended')")
    expect(source).toContain("t('bu.panel.run.field.currentTask')")
    expect(source).toContain("t('bu.panel.run.field.lastActivity')")
    expect(source).toContain("t('bu.task.none')")
    expect(source).toContain('return text === \'—\' ? none : text')
  })

  it('running keeps the stage strip and task detail', () => {
    expect(source).toContain('<StageStrip')
    expect(source).toContain('onPick={onPickTask}')
    expect(source).toContain('<TaskDetail')
    expect(source).toContain('variant="workbench"')
    expect(source).toContain("t('bu.panel.run.pickTask')")
  })
})
