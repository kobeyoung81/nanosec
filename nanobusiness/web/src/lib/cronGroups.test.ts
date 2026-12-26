import { describe, expect, it } from 'vitest'
import type { ApiAgentRef, CronTask } from './cronApi'
import { groupCronTasks } from './cronGroups'

const task = (id: string, agent_id: string): CronTask => ({
  id,
  name: id,
  message: '',
  agent_id,
  schedule: { kind: 'every' },
  mode: 'follow',
  enabled: true,
  state: {},
  channel: '',
  chat_id: '',
  created_at: '',
  updated_at: '',
})

const agent = (id: string, display_name?: string, name?: string): ApiAgentRef => ({ id, display_name, name })

describe('groupCronTasks', () => {
  it('groups by target agent, no empty groups, no loss', () => {
    const tasks = [
      task('a1', 'ag-a'), task('b1', 'ag-b'), task('a2', 'ag-a'),
      task('a3', 'ag-a'), task('b2', 'ag-b'), task('a4', 'ag-a'),
      task('a5', 'ag-a'), task('b3', 'ag-b'), task('a6', 'ag-a'),
      task('b4', 'ag-b'), task('b5', 'ag-b'),
    ]
    const agents = [
      agent('ag-a', '验收甲'), agent('ag-b', '验收乙'),
      agent('empty-1'), agent('empty-2'), agent('empty-3'), agent('empty-4'), agent('empty-5'),
    ]
    const groups = groupCronTasks(tasks, agents)
    expect(groups.length).toBe(2)
    expect(groups.find((g) => g.agentId === 'ag-a')?.tasks.length).toBe(6)
    expect(groups.find((g) => g.agentId === 'ag-b')?.tasks.length).toBe(5)
    expect(groups.reduce((sum, g) => sum + g.tasks.length, 0)).toBe(tasks.length)
    expect(groups.some((g) => g.agentId.startsWith('empty'))).toBe(false)
    const ids = groups.flatMap((g) => g.tasks.map((t) => t.id))
    expect(new Set(ids).size).toBe(tasks.length)
  })

  it('keeps the API order inside a group and sorts groups by label', () => {
    const tasks = [task('b1', 'ag-b'), task('a1', 'ag-a'), task('b2', 'ag-b'), task('a2', 'ag-a')]
    const agents = [agent('ag-b', 'Beta'), agent('ag-a', 'Alpha')]
    const groups = groupCronTasks(tasks, agents)
    expect(groups.map((g) => g.agentId)).toEqual(['ag-a', 'ag-b'])
    expect(groups[0].tasks.map((t) => t.id)).toEqual(['a1', 'a2'])
    expect(groups[1].tasks.map((t) => t.id)).toEqual(['b1', 'b2'])
    expect(groups[0].label).toBe('Alpha')
  })

  it('falls back to the agent id, and leaves an empty agent id unlabelled', () => {
    const tasks = [task('x1', 'ag-gone'), task('u1', ''), task('u2', '')]
    const groups = groupCronTasks(tasks, [])
    const gone = groups.find((g) => g.agentId === 'ag-gone')
    expect(gone?.label).toBe('ag-gone')
    const unknown = groups.find((g) => g.agentId === '')
    expect(unknown?.label).toBe('')
    expect(unknown?.tasks.length).toBe(2)
  })

  it('an unknown agent display name resolves to the agent id', () => {
    const groups = groupCronTasks([task('x1', 'ag-1')], [{ id: 'ag-1' }])
    expect(groups[0].label).toBe('ag-1')
    const named = groupCronTasks([task('x1', 'ag-1')], [agent('ag-1', '', '名字')])
    expect(named[0].label).toBe('名字')
  })
})
