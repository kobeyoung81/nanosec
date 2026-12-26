// The content table's workflow rows: the name leads and the id sits on a small
// second line, falling back to the id when the name is blank. No DOM here, so
// the structure is asserted on the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./ContentArea.tsx', import.meta.url)), 'utf8')
const start = source.indexOf("if (tab === 'workflows')")
const workflowTab = source.slice(start, source.indexOf("if (tab === 'parameters')", start))

describe('workflow table leads with the workflow name', () => {
  it('drops the id column and puts the name above the id', () => {
    const head = workflowTab.slice(workflowTab.indexOf('<TableHeader>'), workflowTab.indexOf('</TableHeader>'))
    expect(head).not.toContain('<TableHead>id</TableHead>')
    expect(head.indexOf("ctx.t('bu.console.form.name')")).toBeGreaterThan(-1)
    expect(head.indexOf("ctx.t('bu.console.form.name')")).toBeLessThan(head.indexOf("ctx.t('bu.console.content.tasksUnit')"))
    expect(workflowTab).toContain('<div className="text-sm">{labelOf(wf.name, wf.id)}</div>')
    expect(workflowTab).toContain('<div className="font-mono text-xs text-muted-foreground">{wf.id}</div>')
    expect(workflowTab.indexOf('labelOf(wf.name, wf.id)')).toBeLessThan(workflowTab.indexOf('{wf.id}</div>'))
    expect(workflowTab).toContain('data-content-workflow={wf.id}')
    expect(workflowTab).toContain('onOpenWorkflow(wf.id)')
  })
})

describe('workflow table falls back to id', () => {
  it('never renders a blank name cell', () => {
    expect(workflowTab).not.toContain('<TableCell className="text-sm">{wf.name}</TableCell>')
    expect(workflowTab).toContain('labelOf(wf.name, wf.id)')
  })
})
