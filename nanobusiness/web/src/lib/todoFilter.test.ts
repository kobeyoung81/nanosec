import { describe, expect, it } from 'vitest'
import { clearFilter, defaultFilter, filterToQuery, isFilterEmpty, statsFilter, toggleValue } from './todoFilter'

describe('todo filter', () => {
  it('builds the query the service parses', () => {
    const filter = {
      ...defaultFilter('default'),
      status: ['schedulable', 'done'],
      type: ['bug'],
      keyword: '  budget ',
      archived: 'only' as const,
    }
    expect(filterToQuery(filter)).toEqual({
      view: 'default',
      state: 'schedulable,done',
      type: 'bug',
      q: 'budget',
      archived: 'only',
    })
  })

  it('sends no empty condition', () => {
    expect(filterToQuery(defaultFilter('triage'))).toEqual({ view: 'triage' })
    expect(isFilterEmpty(defaultFilter())).toBe(true)
    expect(isFilterEmpty({ ...defaultFilter(), keyword: 'x' })).toBe(false)
  })

  it('clears back to the same view', () => {
    const cleared = clearFilter({ ...defaultFilter('triage'), status: ['deferred'], keyword: 'x' })
    expect(cleared).toEqual(defaultFilter('triage'))
  })

  it('opens the list the statistics page counted', () => {
    expect(statsFilter().archived).toBe('include')
    expect(filterToQuery(statsFilter()).archived).toBe('include')
  })

  it('toggles a value in and out', () => {
    expect(toggleValue([], 'bug')).toEqual(['bug'])
    expect(toggleValue(['bug', 'idea'], 'bug')).toEqual(['idea'])
  })
})

describe('priority and sort in the filter', () => {
  it('maps priority and sort', () => {
    const filter = { ...defaultFilter(), priority: ['P1', 'unset'], sort: 'priority' as const }
    expect(filterToQuery(filter)).toEqual({ view: 'default', priority: 'P1,unset', sort: 'priority' })
    expect(isFilterEmpty(filter)).toBe(false)
  })

  it('keeps the default order out of the query', () => {
    expect(filterToQuery(defaultFilter())).toEqual({ view: 'default' })
  })
})
