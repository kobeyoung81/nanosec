import { describe, expect, it } from 'vitest'
import {
  clearConditions,
  defaultWorkbenchState,
  runQuery,
  switchPartition,
  todoQuery,
  visibleViews,
} from './workbenchFilters'

describe('workbench partitions', () => {
  it('keeps both partitions\' conditions when switching', () => {
    let s = defaultWorkbenchState()
    s = { ...s, keyword: '示例甲', todo: { ...s.todo, priority: ['P1'], state: ['triaged'] } }
    s = { ...s, run: { state: 'completed' } }
    const there = switchPartition(s, 'run')
    const back = switchPartition(there, 'todo')
    expect(back.keyword).toBe('示例甲')
    expect(back.todo.priority).toEqual(['P1'])
    expect(back.todo.state).toEqual(['triaged'])
    expect(back.run.state).toBe('completed')
    expect(back.partition).toBe('todo')
  })

  it('clear resets conditions but not the partition', () => {
    let s = switchPartition(defaultWorkbenchState(), 'run')
    s = { ...s, keyword: 'x', todo: { ...s.todo, priority: ['P0'] } }
    const cleared = clearConditions(s)
    expect(cleared.partition).toBe('run')
    expect(cleared.keyword).toBe('')
    expect(cleared.todo.priority).toEqual([])
    expect(cleared.run.state).toBe('running')
  })

  it('todoQuery carries priority and sort; runQuery never does', () => {
    let s = defaultWorkbenchState()
    s = { ...s, keyword: ' bu-demo ', todo: { ...s.todo, priority: ['P1', 'unset'], sort: 'priority' } }
    const tq = todoQuery(s)
    expect(tq.priority).toBe('P1,unset')
    expect(tq.sort).toBe('priority')
    expect(tq.q).toBe('bu-demo')
    const rq = runQuery(s)
    expect(rq.q).toBe('bu-demo')
    expect(rq.priority).toBeUndefined()
    expect(rq.sort).toBeUndefined()
    expect(rq.state).toBe('running')
  })

  it('a run state of all is not sent', () => {
    const s = { ...defaultWorkbenchState(), run: { state: 'all' as const } }
    expect(runQuery(s).state).toBeUndefined()
  })

  it('visibleViews hides triage for members', () => {
    expect(visibleViews('owner')).toEqual(['default', 'triage', 'transferred'])
    expect(visibleViews('triage')).toEqual(['default', 'triage', 'transferred'])
    expect(visibleViews('member')).toEqual(['default', 'transferred'])
    expect(visibleViews('agent')).toEqual(['default', 'transferred'])
  })
})

describe('workbench todo query state', () => {
  it('todoQuery omits state by default and carries reviewed', () => {
    const base = defaultWorkbenchState()
    expect(todoQuery(base)).toEqual({ view: 'default' })
    const reviewed = { ...base, todo: { ...base.todo, state: ['reviewed'] } }
    expect(todoQuery(reviewed)).toEqual({ view: 'default', state: 'reviewed' })
  })
})
