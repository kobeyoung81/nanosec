import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./RunCard.tsx', import.meta.url)), 'utf8')

describe('workbench run card', () => {
  it('two lines, same layout for every state', () => {
    expect((source.match(/data-run-line=/g) ?? []).length).toBe(2)
    expect(source).toContain('data-run-line="top"')
    expect(source).toContain('data-run-line="bottom"')
    expect(source).toContain('data-run-id')
    expect(source).toContain('data-run-state')
    expect(source).toContain('data-selected')
    expect(source).toContain('runBadge')
    expect(source).toContain('py-1.5')
    expect(source).not.toContain('data-run-last-activity')
    expect(source).not.toContain('lastActivityAt')
    expect(source).not.toContain('run.done')
    expect(source).not.toContain('run.total')
  })

  it('first line leads with the workflow name', () => {
    expect(source).toContain('const workflowName = runFlowLabel(run)')
    const top = source.slice(source.indexOf('data-run-line="top"'), source.indexOf('data-run-line="bottom"'))
    expect(top).toContain('{workflowName}')
    expect(top).toContain('text-sm font-medium')
    expect(top.indexOf('{workflowName}')).toBeLessThan(top.indexOf('run.id.slice(-8)'))
    expect(top.indexOf('run.id.slice(-8)')).toBeLessThan(top.indexOf('<Badge'))
    expect(top).toContain('font-mono text-xs text-muted-foreground')
    expect(top).toContain('data-run-time')
  })

  it('second line is the state-aware subline', () => {
    const bottom = source.slice(source.indexOf('data-run-line="bottom"'))
    expect(bottom).toContain('runCardSubline(run, t)')
    expect(source).not.toContain('{run.task}')
    expect(source).toContain("import { runBadge, runCardSubline } from '../../lib/panelTasks'")
  })
})
