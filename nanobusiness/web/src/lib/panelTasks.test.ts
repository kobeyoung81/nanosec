import { describe, expect, it } from 'vitest'

import {
  activeTaskId,
  afterClear,
  afterPage,
  afterPick,
  bucketOf,
  emptySelection,
  fallbackFilter,
  isActionable,
  isHistory,
  neverStarted,
  nextSelection,
  pickCurrent,
  runBadge,
  runCardSubline,
  taskTone,
} from './panelTasks'

const T = (state: string) => ({ state })

describe('panel task helpers', () => {
  it('treats ready, in_progress, assigned and awaiting_human as actionable', () => {
    expect(isActionable('ready')).toBe(true)
    expect(isActionable('in_progress')).toBe(true)
    expect(isActionable('assigned')).toBe(true)
    expect(isActionable('awaiting_human')).toBe(true)
    expect(isActionable('pending')).toBe(false)
    expect(isActionable('completed')).toBe(false)
  })

  it('picks the handoff when nothing is running', () => {
    const tasks = [T('pending'), T('awaiting_human'), T('completed')]
    expect(pickCurrent(tasks)?.state).toBe('awaiting_human')
  })

  it('picks the actionable task even when it is not first', () => {
    const tasks = [T('pending'), T('ready'), T('in_progress')]
    expect(pickCurrent(tasks)?.state).toBe('ready')
  })

  it('falls back to the first unfinished task when nothing is actionable', () => {
    const tasks = [T('completed'), T('awaiting_review'), T('pending')]
    expect(pickCurrent(tasks)?.state).toBe('awaiting_review')
  })

  it('maps states onto the strip tones', () => {
    expect(taskTone('ready')).toBe('current')
    expect(taskTone('completed')).toBe('done')
    expect(taskTone('awaiting_review')).toBe('waiting')
    expect(taskTone('awaiting_human')).toBe('waiting')
    expect(taskTone('pending')).toBe('off')
  })
})

describe('activeTaskId', () => {
  it('activeTaskId falls back to the current stage', () => {
    expect(activeTaskId('x', ['a', 'b'], 'a')).toBe('a')
    expect(activeTaskId('b', ['a', 'b'], 'a')).toBe('b')
    expect(activeTaskId('', [], undefined)).toBe('')
  })

  it('keeps a picked stage from the tasks list even when another task is current', () => {
    expect(activeTaskId('b', ['a', 'b'], 'a')).toBe('b')
    expect(activeTaskId('z', ['a', 'b'], 'a')).toBe('a')
  })
})

describe('run buckets', () => {
  it('buckets a state, keeping an unknown one running', () => {
    expect(bucketOf('running')).toBe('running')
    expect(bucketOf('blocked')).toBe('running')
    expect(bucketOf('completed')).toBe('completed')
    expect(bucketOf('cancelled')).toBe('cancelled')
    expect(bucketOf('failed')).toBe('running')
    expect(bucketOf(undefined)).toBe('running')
  })

  it('treats only finished and cancelled as history', () => {
    expect(isHistory('completed')).toBe(true)
    expect(isHistory('cancelled')).toBe(true)
    expect(isHistory('running')).toBe(false)
    expect(isHistory('blocked')).toBe(false)
    expect(isHistory('failed')).toBe(false)
    expect(isHistory(undefined)).toBe(false)
  })
})

describe('runBadge', () => {
  it('labels each state', () => {
    expect(runBadge({ state: 'completed' })).toEqual({
      label: { kind: 'i18n', key: 'bu.taskState.completed' },
      variant: 'success',
    })
    expect(runBadge({ state: 'cancelled' })).toEqual({
      label: { kind: 'i18n', key: 'bu.panel.state.cancelled' },
      variant: 'outline',
    })
    expect(runBadge({ state: 'blocked', taskState: 'ready' })).toEqual({
      label: { kind: 'i18n', key: 'bu.taskState.ready' },
      variant: 'secondary',
    })
    expect(runBadge({ state: 'blocked', taskState: 'ready', code: 'blocked' })).toEqual({
      label: { kind: 'i18n', key: 'bu.taskState.ready' },
      variant: 'danger',
    })
    expect(runBadge({ state: 'failed' })).toEqual({
      label: { kind: 'raw', text: 'failed' },
      variant: 'secondary',
    })
  })

  it('labels a stalled current task as stalled, not in progress or waiting', () => {
    expect(runBadge({ state: 'running', taskState: 'in_progress', taskStalled: true })).toEqual({
      label: { kind: 'i18n', key: 'bu.taskState.stalled' },
      variant: 'danger',
    })
    expect(runBadge({ state: 'running', taskState: 'in_progress', taskStalled: false })).toEqual({
      label: { kind: 'i18n', key: 'bu.taskState.in_progress' },
      variant: 'secondary',
    })
  })
})

describe('fallbackFilter', () => {
  it('falls back to history only when running is empty', () => {
    expect(fallbackFilter({ running: 0, completed: 3, cancelled: 1 }, 'running')).toBe('completed')
    expect(fallbackFilter({ running: 0, completed: 0, cancelled: 1 }, 'running')).toBe('cancelled')
    expect(fallbackFilter({ running: 0, completed: 0, cancelled: 0 }, 'running')).toBeNull()
    expect(fallbackFilter({ running: 0, completed: 3, cancelled: 1 }, 'all')).toBeNull()
  })
})

describe('neverStarted', () => {
  it('is true only when every bucket is empty', () => {
    expect(neverStarted({ running: 0, completed: 0, cancelled: 0 })).toBe(true)
    expect(neverStarted({ running: 0, completed: 0, cancelled: 1 })).toBe(false)
  })
})

describe('nextSelection', () => {
  it('keeps a selected run that is still on the page', () => {
    expect(nextSelection(['a', 'b'], 'b', false)).toBe('b')
  })

  it('falls back to the first run when the selection left the page', () => {
    expect(nextSelection(['a', 'b'], 'z', false)).toBe('a')
    expect(nextSelection(['a'], '', false)).toBe('a')
  })

  it('clears the page after a filter or search change', () => {
    expect(nextSelection(['a', 'b'], '', true)).toBe('')
    expect(nextSelection(['a', 'b'], 'b', true)).toBe('')
  })

  it('clears an empty page', () => {
    expect(nextSelection([], 'b', false)).toBe('')
    expect(nextSelection([], '', true)).toBe('')
  })
})

describe('run selection', () => {
  it('keeps a cleared list cleared across pages', () => {
    let sel = afterClear()
    sel = afterPage(sel, ['a'])
    expect(sel.selected).toBe('')
    sel = afterPage(sel, ['a', 'b'])
    expect(sel.selected).toBe('')
  })

  it('picks the first row when the reader has not cleared', () => {
    expect(afterPage(emptySelection, ['a', 'b']).selected).toBe('a')
  })

  it('keeps a picked row on the next page', () => {
    expect(afterPage(afterPick('b'), ['a', 'b']).selected).toBe('b')
  })

  it('drops a picked row that left the page', () => {
    expect(afterPage(afterPick('z'), ['a']).selected).toBe('a')
  })

  it('settles an unchanged page without a new object', () => {
    const once = afterPage(emptySelection, ['a'])
    expect(afterPage(once, ['a'])).toBe(once)
  })
})

describe('runCardSubline', () => {
  const t = (key: string) =>
    ({
      'bu.panel.card.completed': '已完成',
      'bu.panel.state.cancelled': '已叫停',
      'bu.panel.noTask': '暂无任务',
    })[key] ?? key

  it('runCardSubline shows the current stage for a running run', () => {
    expect(runCardSubline({ state: 'running', task: 'P2 技术评审' }, t)).toBe('P2 技术评审')
    expect(runCardSubline({ state: 'running', task: '—', reason: '在等：评审' }, t)).toBe('在等：评审')
    expect(runCardSubline({ state: 'running', task: '  ', reason: '' }, t)).toBe('暂无任务')
    expect(runCardSubline({ state: 'running' }, t)).toBe('暂无任务')
  })

  it('runCardSubline gives a readable end phrase for history', () => {
    const completed = runCardSubline({ state: 'completed', task: '—' }, t)
    const cancelled = runCardSubline({ state: 'cancelled', task: '—' }, t)
    expect(completed).toBe(t('bu.panel.card.completed'))
    expect(cancelled).toBe(t('bu.panel.state.cancelled'))
    expect(completed).not.toBe('—')
    expect(cancelled).not.toBe('—')
    expect(completed.length).toBeGreaterThan(0)
    expect(cancelled.length).toBeGreaterThan(0)
    expect(completed).not.toBe(cancelled)
  })
})
