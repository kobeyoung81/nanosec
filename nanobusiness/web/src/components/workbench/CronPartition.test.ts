import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./CronPartition.tsx', import.meta.url)), 'utf8')

describe('workbench cron partition', () => {
  it('row renders name, agent, schedule, enabled, last and next', () => {
    for (const marker of [
      'data-cron-row-name',
      'data-cron-row-agent',
      'data-cron-row-schedule',
      'data-cron-row-enabled',
      'data-cron-row-last',
      'data-cron-row-next',
    ]) {
      expect(source, marker).toContain(marker)
    }
    expect(source).toContain('scheduleLabel(task.schedule, t)')
    expect(source).toContain('formatRun(task.state.last_run_at_ms, t)')
    expect(source).toContain('formatRun(task.state.next_run_at_ms, t)')
    expect(source).toContain('agentLabel(agent, task.agent_id)')
  })

  it('empty state shows the shared key and a create entry', () => {
    expect(source).toContain('data-cron-empty')
    expect(source).toContain("t('bu.cron.empty')")
    expect(source).toContain('data-cron-empty-new')
    expect(source).toContain('onClick={onCreateNew}')
  })

  it('the list has no unit filter', () => {
    expect(source).not.toContain('org_id')
    expect(source).not.toContain('bu_id')
    expect(source).not.toContain('useBuResource')
  })
})
