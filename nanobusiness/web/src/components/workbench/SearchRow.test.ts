import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./SearchRow.tsx', import.meta.url)), 'utf8')

describe('workbench search row', () => {
  it('start button is a labelled small icon button rendered only when canStart', () => {
    expect(source).toContain('canStart ?')
    expect(source).toContain('data-bu-start')
    expect(source).toContain('aria-label={t(\'bu.panel.start\')}')
    expect(source).toContain('title={t(\'bu.panel.start\')}')
    expect(source).toContain('h-8 w-8')
    expect(source).toContain('data-workbench-search')
    expect((source.match(/data-bu-start/g) ?? []).length).toBe(1)
    expect((source.match(/data-workbench-search/g) ?? []).length).toBe(1)
  })
})
