import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./RunTaskList.tsx', import.meta.url)), 'utf8')

describe('workbench run task list', () => {
  it('every task row has a process entry', () => {
    expect(source).toContain('<ul data-run-tasks=""')
    expect(source).toContain('{tasks.map((task) => (')
    expect((source.match(/<TaskProcess/g) ?? []).length).toBe(1)
    expect(source.indexOf('<TaskProcess')).toBeGreaterThan(source.indexOf('data-run-task-pick'))
    expect(source).not.toContain('.filter(')
  })

  it('a row names the task, its key, state, assignee and update time', () => {
    expect(source).toContain('data-run-task={task.key}')
    expect(source).toContain('data-task-state={task.state}')
    expect(source).toContain("data-task-current={task.id === currentId ? 'true' : undefined}")
    expect(source).toContain('data-run-task-pick={task.key}')
    expect(source).toContain('aria-pressed={task.id === activeId}')
    expect(source).toContain('data-run-task-name=""')
    expect(source).toContain('data-run-task-key=""')
    expect(source).toContain('data-run-task-assignee=""')
    expect(source).toContain('data-run-task-updated=""')
    expect(source).toContain('taskStateLabel(task.state, task.stalled)')
    expect(source).toContain('onClick={() => onPick(task.id)}')
  })

  it('the list is capped and scrolls inside itself', () => {
    expect(source).toContain('max-h-72 overflow-y-auto')
    expect(source).toContain('workflowId={workflowId}')
  })
})
