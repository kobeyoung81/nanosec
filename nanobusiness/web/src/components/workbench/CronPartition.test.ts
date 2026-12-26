import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./CronPartition.tsx', import.meta.url)), 'utf8')

describe('workbench cron partition', () => {
  it('no list header row', () => {
    expect(source).not.toContain('data-cron-new')
    expect(source).not.toContain('data-cron-empty-new')
    expect(source).not.toContain('bu.cron.col.name')
    expect(source).not.toContain('onCreateNew')
  })

  it('group header toggles and shows the count', () => {
    expect(source).toContain('groupCronTasks(tasks, agents)')
    expect(source).toContain('data-cron-group={group.agentId}')
    expect(source).toContain('aria-expanded={open}')
    expect(source).toContain("aria-label={t('bu.cron.group.label'")
    expect(source).toContain('data-cron-group-name')
    expect(source).toContain('data-cron-group-count')
    expect(source).toContain('setCollapsed((current) => ({ ...current, [group.agentId]: !current[group.agentId] }))')
    expect(source).toMatch(/open\s*\?\s*group\.tasks\.map/)
    expect(source).toContain(': null}')
  })

  it('groups start expanded', () => {
    expect(source).toContain('useState<Record<string, boolean>>({})')
    expect(source).toContain('const open = !collapsed[group.agentId]')
    expect(source).toContain("const name = group.agentId ? group.label : t('bu.cron.group.unknown')")
  })

  it('card is loose and shows six items', () => {
    expect(source).toContain('min-h-[56px]')
    expect(source).toContain('py-2.5')
    expect(source).toContain('text-sm font-medium')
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

  it('card shows selection and picks the task', () => {
    expect(source).toContain('data-cron-row={task.id}')
    expect(source).toContain('aria-pressed={selected}')
    expect(source).toContain('onClick={() => onPick(task)}')
  })

  it('empty state shows the shared key with no second create entry', () => {
    expect(source).toContain('data-cron-empty')
    expect(source).toContain("t('bu.cron.empty')")
  })

  it('the list has no unit filter', () => {
    expect(source).not.toContain('org_id')
    expect(source).not.toContain('bu_id')
    expect(source).not.toContain('useBuResource')
  })
})
