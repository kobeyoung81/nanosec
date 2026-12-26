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

describe('TaskDetail variants', () => {
  it('workbench variant stacks the four blocks in one column', () => {
    expect(source).toContain("variant === 'workbench'")
    expect(source).toContain('flex flex-col gap-3')
    expect(source).toContain('lg:grid-cols-3')
    for (const block of ['reads', 'writes', 'rework', 'evidence']) {
      expect(source).toContain(`data-task-block="${block}"`)
    }
    expect(source).toContain("variant = 'console'")
  })

  it('workbench submit selects are shared', () => {
    expect((source.match(/<select/g) ?? []).length).toBe(2)
    expect(source).toContain('data-locator-type={w.asset}')
    expect(source).toContain('data-submit-outcome=""')
    expect(source).toContain('<SelectField')
    expect(source).toContain('isWorkbench ? (')
    expect(source).toContain("{ value: 'inline', label: ctx.t('bu.task.locator.inline') }")
    expect(source).toContain("{ value: 'approved', label: ctx.t('bu.task.approved') }")
  })
})

describe('task header leads with the task name', () => {
  it('puts the name in the h2 and the key on the small meta line below', () => {
    expect(source).toContain('<h2 className="text-lg font-semibold">{labelOf(t.title, t.key)}</h2>')
    expect(source).not.toContain('{t.key} · {t.title}')
    expect(source).toContain('<span className="font-mono">{t.key}</span>')
    const heading = source.indexOf('<h2 className="text-lg font-semibold">')
    const key = source.indexOf('<span className="font-mono">{t.key}</span>')
    expect(heading).toBeGreaterThan(-1)
    expect(key).toBeGreaterThan(heading)
    const meta = source.lastIndexOf('mt-1 text-xs text-muted-foreground', key)
    expect(meta).toBeGreaterThan(-1)
    expect(key - meta).toBeLessThan(120)
  })
})
