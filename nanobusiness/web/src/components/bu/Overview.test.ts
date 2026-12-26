// The overview's recent-runs table: the workflow name leads and the run number
// is gone from the visible text. The package has no DOM, so this is asserted on
// the source.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./Overview.tsx', import.meta.url)), 'utf8')
const tableStart = source.indexOf('data-bu-recent-runs')
const recent = source.slice(tableStart)

describe('recent runs show the workflow name without a number column', () => {
  it('drops the # column and leads with the workflow column', () => {
    const head = recent.slice(recent.indexOf('<TableHeader>'), recent.indexOf('</TableHeader>'))
    expect(head).not.toContain('<TableHead>#</TableHead>')
    expect(head.indexOf("ctx.t('bu.console.col.workflow')")).toBeGreaterThan(-1)
    expect(head.indexOf("ctx.t('bu.console.col.workflow')")).toBeLessThan(head.indexOf("ctx.t('bu.console.col.task')"))
  })

  it('renders the workflow name as the cell text and keeps the run id on the row only', () => {
    expect(recent).toContain('<TableCell className="text-sm">{runFlowLabel(r)}</TableCell>')
    expect(recent).not.toContain('r.id.slice(-6)')
    expect(recent).not.toContain('{r.flow}')
    expect(recent).toContain('data-recent-run={r.id}')
    expect(recent).toContain('{r.task}')
  })

  it('imports the shared label helper', () => {
    expect(source).toContain("import { runFlowLabel } from '../../lib/buDisplay'")
  })
})
