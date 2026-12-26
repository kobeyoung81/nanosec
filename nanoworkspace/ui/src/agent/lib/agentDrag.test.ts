import { describe, expect, it } from 'vitest'

import type { Agent } from './agentApi'
import type { AgentGroup } from './agentGroups'
import {
  CLICK_SUPPRESS_MS,
  HOLD_MS,
  HOLD_SLOP_PX,
  agentDropTarget,
  ghostLabel,
  groupDropTarget,
  holdCancelled,
  insertID,
  moveGroupOrder,
} from './agentDrag'

function agent(id: string, displayName = id): Agent {
  return { id, display_name: displayName, status: 'running', type_id: 'build' } as Agent
}
function group(id: string, name: string, position = 0): AgentGroup {
  return { id, name, position, agents: [] }
}

// The sidebar's long press carries the artifact library's numbers
// (nanoartifacts/web/src/app.tsx: 350ms, 6px). A hold shorter than the timer
// stays a click; moving past the slop hands the gesture back to scrolling.
describe('长按阈值 350ms / 6px', () => {
  it('长按阈值 350ms / 6px', () => {
    expect(HOLD_MS).toBe(350)
    expect(HOLD_SLOP_PX).toBe(6)
  })

  it('点击抑制窗口 300ms', () => {
    expect(CLICK_SUPPRESS_MS).toBe(300)
  })

  it('6px 内抖动不取消、7px 取消', () => {
    expect(holdCancelled(0, 0, 5, 0)).toBe(false)
    expect(holdCancelled(0, 0, 6, 0)).toBe(false)
    expect(holdCancelled(0, 0, 7, 0)).toBe(true)
    expect(holdCancelled(0, 0, 0, 7)).toBe(true)
    expect(holdCancelled(0, 0, -7, 0)).toBe(true)
    expect(holdCancelled(0, 0, 0, -7)).toBe(true)
  })
})

describe('agentDropTarget', () => {
  const top = 100
  const height = 32

  it('行 20% 前 / 80% 后', () => {
    expect(agentDropTarget('a', 'g1', 'b', top + 0.2 * height, top, height)).toEqual({
      overID: 'g1',
      overAgentID: 'b',
      placement: 'before',
    })
    expect(agentDropTarget('a', 'g1', 'b', top + 0.8 * height, top, height)).toEqual({
      overID: 'g1',
      overAgentID: 'b',
      placement: 'after',
    })
  })

  it('无行 → 当前（归组末尾）', () => {
    expect(agentDropTarget('a', 'g2', null, 0, 0, 0)).toEqual({
      overID: 'g2',
      overAgentID: null,
      placement: 'after',
    })
    // The ungrouped bucket is a section whose id is the empty string.
    expect(agentDropTarget('a', '', null, 0, 0, 0)).toEqual({
      overID: '',
      overAgentID: null,
      placement: 'after',
    })
  })

  it('自身行 → null', () => {
    expect(agentDropTarget('a', 'g1', 'a', top + 0.2 * height, top, height)).toBeNull()
    expect(agentDropTarget('a', 'g1', 'a', top + 0.8 * height, top, height)).toBeNull()
  })
})

describe('groupDropTarget', () => {
  const top = 40
  const height = 80

  it('groupDropTarget 20% 前 / 80% 后', () => {
    expect(groupDropTarget('g3', 'g1', top + 0.2 * height, top, height)).toEqual({
      overID: 'g1',
      placement: 'before',
    })
    expect(groupDropTarget('g3', 'g1', top + 0.8 * height, top, height)).toEqual({
      overID: 'g1',
      placement: 'after',
    })
  })

  it('自身段不作落点', () => {
    expect(groupDropTarget('g3', 'g3', top + 0.2 * height, top, height)).toBeNull()
    expect(groupDropTarget('g3', 'g3', top + 0.8 * height, top, height)).toBeNull()
  })
})

describe('moveGroupOrder', () => {
  const groups = [group('g1', '一', 0), group('g2', '二', 1), group('g3', '三', 2)]

  it('moveGroupOrder 三组换序', () => {
    const next = moveGroupOrder(groups, 'g3', 'g1', 'before')
    expect(next?.map((item) => item.id)).toEqual(['g3', 'g1', 'g2'])
    expect(next?.map((item) => item.position)).toEqual([0, 1, 2])
    // The input is the rollback reference: it must not be rewritten in place.
    expect(groups.map((item) => item.id)).toEqual(['g1', 'g2', 'g3'])
  })

  it('同序与未知 id 返回 null（不发请求）', () => {
    expect(moveGroupOrder(groups, 'g1', 'g2', 'before')).toBeNull()
    expect(moveGroupOrder(groups, 'g1', 'g1', 'before')).toBeNull()
    expect(moveGroupOrder(groups, 'gone', 'g1', 'before')).toBeNull()
    expect(moveGroupOrder(groups, 'g2', 'gone', 'before')).toBeNull()
  })
})

describe('insertID', () => {
  it('insertID 换序', () => {
    expect(insertID(['a', 'b', 'c'], 'a', 'c', 'after')).toEqual(['b', 'c', 'a'])
    expect(insertID(['a', 'b', 'c'], 'c', 'a', 'before')).toEqual(['c', 'a', 'b'])
  })

  it('insertID 原序不动', () => {
    expect(insertID(['a', 'b', 'c'], 'a', 'b', 'before')).toEqual(['a', 'b', 'c'])
  })

  it('insertID 追加组尾', () => {
    expect(insertID(['d'], 'a', null, 'after')).toEqual(['d', 'a'])
    expect(insertID(['a', 'b'], 'a', 'gone', 'before')).toEqual(['b', 'a'])
  })

  it('不改入参（回滚用的上一份顺序）', () => {
    const ids = ['a', 'b', 'c']
    insertID(ids, 'a', 'c', 'after')
    expect(ids).toEqual(['a', 'b', 'c'])
  })
})

describe('ghostLabel', () => {
  const agents = [agent('a', 'Alpha'), agent('b', '')]
  const groups = [group('g1', '研究组')]

  it('浮层带既有名称，缺省回落 id，找不到为空', () => {
    expect(ghostLabel('agent', 'a', agents, groups)).toBe('Alpha')
    expect(ghostLabel('agent', 'b', agents, groups)).toBe('b')
    expect(ghostLabel('agent', 'gone', agents, groups)).toBe('')
    expect(ghostLabel('group', 'g1', agents, groups)).toBe('研究组')
    expect(ghostLabel('group', 'gone', agents, groups)).toBe('')
    expect(ghostLabel('other', 'a', agents, groups)).toBe('')
  })
})
