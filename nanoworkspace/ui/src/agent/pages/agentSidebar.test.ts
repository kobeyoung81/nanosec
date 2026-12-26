// The agent sidebar's source contract: pinned section height, group collapse,
// and the long-press drag. The package has no DOM (vitest runs in node), so the
// wiring is pinned at the source and the placement logic is unit-tested in
// lib/agentDrag.test.ts. What cannot be measured here — real scroll, real
// ghost position, touch gestures — is accepted on dev.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import { CLICK_SUPPRESS_MS, HOLD_MS, HOLD_SLOP_PX } from '../lib/agentDrag'

const read = (path: string) => readFileSync(fileURLToPath(new URL(path, import.meta.url)), 'utf8')

const PAGE = read('./AgentPage.tsx')
const PINNED = read('../components/agent/PinnedSection.tsx')
const ITEM = read('../components/agent/AgentListItem.tsx')
const HEADER = read('../components/agent/AgentGroupHeader.tsx')
const SECTION = read('../components/agent/AgentGroupSection.tsx')
const HOOK = read('../hooks/usePointerDrag.ts')
const CHANNEL_ROW = read('../components/agent/ChannelRow.tsx')
const INLINE = read('../components/agent/InlineAgentSessions.tsx')

/** The slice of `text` between two markers; fails loudly when a marker is gone. */
function between(text: string, start: string, end: string): string {
  const from = text.indexOf(start)
  expect(from, `missing ${start}`).toBeGreaterThanOrEqual(0)
  const to = text.indexOf(end, from + start.length)
  expect(to, `missing ${end} after ${start}`).toBeGreaterThan(from)
  return text.slice(from, to + end.length)
}

/** The slice of a `commitAgentMove` / `reorderGroups` body used by AC-26. */
function bodyOf(text: string, marker: string, closing: string): string {
  const from = text.indexOf(marker)
  expect(from, `missing ${marker}`).toBeGreaterThanOrEqual(0)
  const to = text.indexOf(closing, from)
  expect(to, `missing ${closing} after ${marker}`).toBeGreaterThan(from)
  return text.slice(from, to)
}

describe('置顶区可随内容展开', () => {
  it('置顶区可随内容展开', () => {
    // No cap and no inner scroller: the pinned block grows and pushes the rest
    // of the sidebar down; the panel's own list is the only scroller.
    expect(PINNED).not.toContain('max-h-')
    expect(PINNED).not.toContain('overflow-y-auto')
    expect(PINNED).toContain('data-pinned-body')
    expect(PINNED).toContain('data-pinned-list')
    expect(PINNED).toContain('data-pinned-count')
    // AC-3: that outer list still scrolls the whole panel.
    expect(PAGE).toContain('min-h-0 flex-1 overflow-y-auto p-2')
  })

  it('置顶区在正常流里，不限高不叠压', () => {
    const sectionClass = /<section className="([^"]*)"/.exec(PINNED)?.[1] ?? ''
    expect(sectionClass).toContain('mb-1 flex flex-col')
    expect(sectionClass).not.toMatch(/max-h-|absolute|sticky|fixed/)
    expect(PINNED).toContain('data-object-section="pinned"')
  })

  it('置顶区顺序不变', () => {
    const block = between(PAGE, '<PinnedSection', '</PinnedSection>')
    expect(block).toContain('count={pinnedRows.length + pinnedThreadRows.length}')
    const agentRows = block.indexOf('pinnedRows.map')
    const channelRows = block.indexOf('pinnedThreadRows.map')
    expect(agentRows).toBeGreaterThanOrEqual(0)
    expect(channelRows).toBeGreaterThan(agentRows)
    expect(PINNED).toContain("t('agent.pinned')")
  })
})

describe('分组开合只由点击改变', () => {
  it('分组开合只由点击改变', () => {
    // Only the click (toggleGroup) and the delete cleanup write the collapse
    // list; the effect that bounced a fresh collapse open is gone.
    expect(PAGE.match(/writeState\('agentGroups', 'collapsed'/g)?.length ?? 0).toBe(2)
    expect(PAGE).not.toContain('collapsedGroups.includes(groupID)')
    expect(PAGE).not.toContain('Selecting an agent that lives in a collapsed group')
  })

  it('no hook dependency list still names collapsedGroups', () => {
    const hookDeps = [...PAGE.matchAll(/\n\s*\}, \[([^\]]*)\]\)/g)].map((match) => match[1])
    expect(hookDeps.length).toBeGreaterThan(0)
    expect(hookDeps.filter((deps) => deps.includes('collapsedGroups'))).toEqual([])
  })

  it('the collapse writes are toggleGroup and the delete cleanup', () => {
    const toggle = bodyOf(PAGE, 'const toggleGroup = useCallback(', '}, [])')
    expect(toggle).toContain("writeState('agentGroups', 'collapsed', next)")
    expect(toggle).toContain('current.includes(groupID)')
    // AC-7: the initial value still comes from local storage.
    expect(PAGE).toContain("readState<string[]>('agentGroups', 'collapsed', parseStringList, [])")
  })

  it('组体与折叠按钮仍然只由 collapse 状态驱动', () => {
    expect(SECTION).toContain('collapsed ? null : (')
    expect(HEADER).toContain('onClick={onToggle}')
    expect(HEADER).toContain('aria-expanded={!collapsed}')
    expect(PAGE).toContain('collapsed={collapsedGroups.includes(bucket.id)}')
    expect(PAGE).toContain('onToggle={() => toggleGroup(bucket.id)}')
    // AC-8: the inline session list does not touch the collapse state.
    expect(INLINE).not.toContain('collapsed')
  })

  it('未分组同样只由点击改变', () => {
    expect(PAGE).toContain('onToggle={() => toggleGroup(bucket.id)}')
    expect(PAGE).toContain('collapsed={collapsedGroups.includes(bucket.id)}')
    expect(between(PAGE, 'const toggleGroup = useCallback(', '}, [])')).toContain('current.includes(groupID)')
  })

  it('收起态分组头信息仍在', () => {
    const header = between(HEADER, 'onClick={onToggle}', '</button>')
    expect(header).toContain('{name}')
    expect(header).toContain('bucket.agents.length')
    expect(header).toContain('<AttentionDots')
    expect(HEADER).toContain("t('agent.groups.newAgentInGroup')")
    expect(HEADER).toContain("t('agent.groups.rename')")
    expect(HEADER).toContain("t('agent.groups.delete')")
    expect(HEADER).toContain('aria-expanded={!collapsed}')
  })
})

describe('智能体面板不再有拖拽把手', () => {
  it('智能体面板不再有拖拽把手', () => {
    expect(ITEM).not.toContain('GripVertical')
    expect(HEADER).not.toContain('GripVertical')
    expect(HEADER).not.toContain('groups.reorder')
    expect(PAGE).not.toContain('onGripPointerDown')
    // The row keeps the anchors the panels and the acceptance scripts look for.
    expect(ITEM).toContain('data-agent-select')
    expect(ITEM).toContain('data-agent-expand')
    expect(ITEM).toContain("t('agent.agentActions'")
    expect(HEADER).toContain("t('agent.groups.actions'")
  })
})

describe('行主体长按起拖、浮层带名称', () => {
  it('行主体长按起拖、浮层带名称', () => {
    expect(HOOK).toContain('window.setTimeout')
    expect(HOOK).toContain('HOLD_MS')
    expect(HOOK).toContain('holdCancelled')
    const select = between(ITEM, '<button', 'data-agent-select={agent.id}')
    expect(select).toContain('onPointerDown={onPressStart}')
    expect(select).toContain('onClick={onSelect}')
    expect(PAGE).toContain('data-agent-drag-ghost')
    expect(PAGE).toContain('drag.x + 14')
    expect(PAGE).toContain('drag.y + 12')
    expect(PAGE).toContain('ghostLabel(')
    expect(PAGE).toContain('onPressStart={pressStart}')
    expect(SECTION).toContain("onPressStart('agent', agent.id, event)")
    expect(SECTION).toContain("onPressStart('group', bucket.id, event)")
  })

  it('短按仍走点击', () => {
    const row = between(ITEM, '<button', 'data-agent-select={agent.id}')
    expect(row).toContain('onClick={onSelect}')
    expect(row).toContain('onPointerDown={onPressStart}')
    expect(ITEM).toContain('data-agent-select={agent.id}')
    expect(HOLD_MS).toBe(350)
  })

  it('6px 内抖动不取消、7px 取消（按压期）', () => {
    // The press-phase move cancels the hold instead of entering a drag.
    expect(HOOK).toContain('if (holdCancelled(startX, startY, move.clientX, move.clientY))')
    expect(HOOK).toContain('detach()')
    // No permanent touch-action: none — a swipe before the hold is a scroll.
    expect(ITEM).not.toContain('touch-none')
    expect(ITEM).not.toContain('touch-action')
    expect(HEADER).not.toContain('touch-none')
    expect(HEADER).not.toContain('touch-action')
  })
})

describe('三档落点指示互斥', () => {
  it('三档落点指示互斥', () => {
    expect(PAGE).toContain('&& drag.overAgentID === null')
    expect(SECTION).toContain("data-agent-drop={dropTarget ? 'inside' : undefined}")
    expect(SECTION).toContain('data-group-drop-line')
    expect(ITEM).toContain('data-agent-drop-line="before"')
    expect(ITEM).toContain('data-agent-drop-line="after"')
  })
})

describe('Esc 与 pointercancel 取消不提交', () => {
  it('Esc 与 pointercancel 取消不提交', () => {
    expect(HOOK).toContain("event.key === 'Escape'")
    expect(HOOK).toContain("window.addEventListener('pointercancel'")
    expect(HOOK).toContain('finish(false)')
    // The Escape branch itself cancels (not just another cancel path).
    const escape = between(HOOK, "if (event.key === 'Escape') {", '}')
    expect(escape).toContain('finish(false)')
    // onCommit is reached from one guarded place only: a commit with a target.
    expect(HOOK.match(/commitRef\.current\(/g)?.length ?? 0).toBe(1)
    expect(HOOK).toContain('if (commit && current && current.overID !== null)')
  })
})

describe('拖完吞掉点击', () => {
  it('拖完吞掉点击', () => {
    expect(CLICK_SUPPRESS_MS).toBe(300)
    expect(HOOK).toContain("window.addEventListener('click', onClick, true)")
    expect(HOOK).toContain('click.stopPropagation()')
    expect(HOOK).toContain('click.preventDefault()')
    expect(HOOK).toContain('window.setTimeout(cleanup, CLICK_SUPPRESS_MS)')
    expect(HOOK).toContain("window.removeEventListener('click', onClick, true)")
  })
})

describe('置顶行、频道行、未分组头不能起拖', () => {
  it('置顶行、频道行、未分组头不能起拖', () => {
    const pinned = between(PAGE, '<PinnedSection', '</PinnedSection>')
    expect(pinned).not.toContain('onPressStart')
    expect(CHANNEL_ROW).not.toContain('onPointerDown')
    expect(HEADER).toContain('onPointerDown={real ? onPressStart : undefined}')
  })
})

describe('与作品库同值', () => {
  it('与作品库同值', () => {
    expect(HOLD_MS).toBe(350)
    expect(HOLD_SLOP_PX).toBe(6)
    expect(CLICK_SUPPRESS_MS).toBe(300)
  })
})

describe('触屏：拖动期拦滚动、常驻不选字', () => {
  it('触屏：拖动期拦滚动、常驻不选字', () => {
    expect(HOOK).toContain("window.addEventListener('touchmove', onTouchMove, { passive: false })")
    expect(HOOK).toContain('move.preventDefault()')
    expect(HOOK).toContain("window.addEventListener('contextmenu', onContextMenu)")
    expect(HOOK).toContain('menu.preventDefault()')
    expect(HOOK).toContain("window.removeEventListener('touchmove', onTouchMove)")
    expect(HOOK).toContain("window.removeEventListener('contextmenu', onContextMenu)")
    expect(ITEM).toContain('select-none')
    expect(ITEM).toContain('-webkit-touch-callout')
    expect(HEADER).toContain('select-none')
    expect(HEADER).toContain('-webkit-touch-callout')
  })
})

describe('行内交互不变', () => {
  it('行内交互不变', () => {
    expect(ITEM).toContain('data-agent-expand')
    expect(ITEM).toContain("t('agent.agentActions'")
    expect(ITEM).toContain("t('agent.pin')")
    expect(ITEM).toContain("t('agent.unpin')")
    expect(ITEM).toContain("t('agent.groups.moveTo')")
    expect(ITEM).toContain('FolderInput')
    expect(ITEM).toContain("t('common.edit')")
    expect(ITEM).toContain("t('common.delete')")
    expect(PAGE).toContain('onMoveAgent={(agentID, groupID) => void moveAgent(agentID, groupID)}')
  })
})

describe('写入失败回滚不变', () => {
  it('写入失败回滚不变', () => {
    expect(PAGE).toContain('insertID(')
    const move = bodyOf(PAGE, 'const commitAgentMove = useCallback(', '\n    [t],')
    expect(move).toContain('insertID(nextUngrouped, agentID, overAgentID, placement)')
    expect(move).toContain('insertID(target.agents, agentID, overAgentID, placement)')
    expect(move).toContain('setGroups(previousGroups)')
    expect(move).toContain('setUngrouped(previousUngrouped)')
    expect(move).toContain('setAgents(previousAgents)')
    expect(move).toContain('toast.error')
    expect(move).toContain('arrangeAgents(')
    const reorder = bodyOf(PAGE, 'const reorderGroups = useCallback(', '\n    [t],')
    expect(reorder).toContain('setGroups(previous)')
    expect(reorder).toContain('toast.error')
  })
})

describe('原地放下不留残留', () => {
  it('原地放下不留残留', () => {
    expect(HOOK).toContain('setDrag(null)')
    expect(HOOK).toContain('if (commit && current && current.overID !== null)')
    // The drag resolution refuses the item itself as a target.
    expect(PAGE).toContain('groupDropTarget(draggedID, overID')
    expect(PAGE).toContain('agentDropTarget(draggedID, overID')
  })

  it('commitDrop 仍走 moveGroupOrder 与 reorderGroups', () => {
    const commit = bodyOf(PAGE, 'const commitDrop = (drop: PointerDrag) => {', '\n  }')
    expect(commit).toContain('moveAgent(')
    expect(commit).toContain('moveGroupOrder(')
    expect(commit).toContain('reorderGroups(')
  })
})
