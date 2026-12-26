import { describe, expect, it } from 'vitest'
import {
  ALL_VALUE,
  clearCurrent,
  defaultTodoConditions,
  defaultWorkbenchState,
  runQuery,
  stateFilterValue,
  stateFromFilterValue,
  switchPartition,
  todoQuery,
  visibleViews,
} from './workbenchFilters'

describe('workbench partitions', () => {
  it("keeps both partitions' conditions when switching", () => {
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

  it('clearCurrent resets only the current partition', () => {
    let s = switchPartition(defaultWorkbenchState(), 'run')
    s = { ...s, keyword: 'x', todo: { ...s.todo, priority: ['P0'], view: 'transferred' }, run: { state: 'completed' } }
    const todoCleared = clearCurrent(s, 'todo')
    expect(todoCleared.partition).toBe('run')
    expect(todoCleared.keyword).toBe('')
    expect(todoCleared.todo).toEqual({ view: 'default', state: [], priority: [] })
    expect(todoCleared.run.state).toBe('completed')
    const runCleared = clearCurrent(s, 'run')
    expect(runCleared.keyword).toBe('')
    expect(runCleared.run.state).toBe('running')
    expect(runCleared.todo).toEqual({ view: 'transferred', state: [], priority: ['P0'] })
    expect(runCleared.partition).toBe('run')
    const cronCleared = clearCurrent(s, 'cron')
    expect(cronCleared.keyword).toBe('')
    expect(cronCleared.todo).toEqual(s.todo)
    expect(cronCleared.run).toEqual(s.run)
  })

  it('todoQuery never emits sort', () => {
    let s = defaultWorkbenchState()
    s = { ...s, keyword: ' bu-demo ', todo: { ...s.todo, priority: ['P1', 'unset'] } }
    const tq = todoQuery(s)
    expect(tq).toEqual({ view: 'default', priority: 'P1,unset', q: 'bu-demo' })
    expect(tq.sort).toBeUndefined()
  })

  it('todoQuery composes state, priority and keyword and clear resets them keeping the partition', () => {
    let s = switchPartition(defaultWorkbenchState(), 'run')
    s = {
      ...s,
      keyword: ' 叠甲 ',
      todo: { view: 'default', state: ['schedulable'], priority: ['P1'] },
    }
    expect(todoQuery(s)).toEqual({ view: 'default', state: 'schedulable', priority: 'P1', q: '叠甲' })
    const cleared = clearCurrent(s, 'todo')
    expect(cleared.partition).toBe('run')
    expect(cleared.keyword).toBe('')
    expect(cleared.todo).toEqual({ view: 'default', state: [], priority: [] })
    expect(cleared.run.state).toBe('running')
  })

  it('keyword is shared, conditions stay apart', () => {
    const s = {
      ...defaultWorkbenchState(),
      keyword: '示例',
      todo: { view: 'default' as const, state: ['schedulable'], priority: ['P1'] },
      run: { state: 'completed' as const },
    }
    expect(todoQuery(s).q).toBe('示例')
    expect(runQuery(s).q).toBe('示例')
    expect(todoQuery(s).state).toBe('schedulable')
    expect(runQuery(s).state).toBe('completed')
    expect(clearCurrent(s, 'todo').run.state).toBe('completed')
    expect(clearCurrent(s, 'run').todo).toEqual(s.todo)
  })

  it('todoQuery emits the view', () => {
    const base = defaultWorkbenchState()
    const s = { ...base, todo: { ...base.todo, view: 'transferred' as const } }
    expect(todoQuery(s).view).toBe('transferred')
  })

  it('runQuery carries keyword and state but never priority or sort', () => {
    let s = defaultWorkbenchState()
    s = { ...s, keyword: ' bu-demo ', todo: { ...s.todo, priority: ['P1'] } }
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

  it('all maps to no state while done and reviewed map to explicit state', () => {
    expect(ALL_VALUE).toBe('all')
    expect(stateFromFilterValue('all')).toEqual([])
    expect(stateFilterValue([])).toBe('all')
    expect(stateFromFilterValue('done')).toEqual(['done'])
    expect(stateFromFilterValue('reviewed')).toEqual(['reviewed'])

    const done = { ...defaultWorkbenchState(), todo: { ...defaultTodoConditions(), state: stateFromFilterValue('done') } }
    expect(todoQuery(done).state).toBe('done')
    const reviewed = { ...done, todo: { ...done.todo, state: stateFromFilterValue('reviewed') } }
    expect(todoQuery(reviewed).state).toBe('reviewed')
    const all = { ...done, todo: { ...done.todo, state: stateFromFilterValue('all') } }
    expect(todoQuery(all)).toEqual({ view: 'default' })
    expect('state' in todoQuery(all)).toBe(false)
  })

  it('defaultTodoConditions has no sort field', () => {
    expect(defaultTodoConditions()).toEqual({ view: 'default', state: [], priority: [] })
  })
})

describe('cron partition', () => {
  it('switching to cron only changes partition and keeps both work conditions', () => {
    let s = defaultWorkbenchState()
    s = { ...s, keyword: 'x', todo: { ...s.todo, priority: ['P1'] }, run: { state: 'completed' } }
    const cron = switchPartition(s, 'cron')
    expect(cron.partition).toBe('cron')
    expect(cron.keyword).toBe('x')
    expect(cron.todo.priority).toEqual(['P1'])
    expect(cron.run.state).toBe('completed')
    expect(todoQuery(cron)).toEqual(todoQuery(s))
    expect(runQuery(cron)).toEqual(runQuery(s))
    // The default partition is still the backlog.
    expect(defaultWorkbenchState().partition).toBe('todo')
  })
})
