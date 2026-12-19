import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./TaskDetail.tsx', import.meta.url)), 'utf8')

describe('TaskDetail stalled badge, resume and last activity', () => {
  it('uses the shared stalled label and resume rule', () => {
    expect(source).toContain('taskStateLabel(t.state, t.stalled)')
    expect(source).toContain('canResumeTask(t.state, t.stalled, t.dispatchAttempts)')
    expect(source).not.toContain("t.state === 'in_progress' && t.stalled")
  })

  it('shows the last activity time only when the task carries one', () => {
    expect(source).toContain('data-task-last-activity')
    expect(source).toContain("ctx.t('bu.task.lastActivity')")
    expect(source).toContain('t.lastActivityAt ?')
  })
})
