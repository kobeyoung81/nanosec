import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./StageStrip.tsx', import.meta.url)), 'utf8')

describe('workbench stage strip', () => {
  it('stage items render only task names with the untitled placeholder', () => {
    expect(source).toContain('titleByKey.get(task.key)')
    expect(source).toContain('bu.panel.task.untitled')
    expect(source).toContain('data-task-chip={task.key}')
    expect(source).toContain('data-task-current={task.id === currentId')
    expect(source).toContain('data-task-actionable={isActionable(task.state)')
    expect(source).not.toContain('taskStateLabel')
    expect(source).not.toContain('bu.taskState')
    expect(source).not.toMatch(/>\s*\{task\.key\}/)
    expect(source).not.toMatch(/>\s*\{task\.id\}/)
  })

  it('strip container is a flex sibling with data-task-strip', () => {
    expect(source).toContain('data-task-strip=""')
    expect(source).toContain('shrink-0')
    expect(source).toContain('gap-px')
    expect(source).toContain('bu.panel.stage.label')
  })

  it('steps use a directional clipped shape and pick a task on click', () => {
    expect(source).toContain('clipPath')
    expect(source).toContain('polygon(')
    expect(source).toContain('50%')
    expect(source).toContain('onClick={() => onPick(task.id)}')
    expect(source).toContain('aria-current={selected ? \'step\' : undefined}')
    expect(source).toContain('<button')
  })
})
