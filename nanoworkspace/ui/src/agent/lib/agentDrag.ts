// Pure helpers behind the sidebar's pointer drag. The pointer plumbing lives in
// usePointerDrag; what lands where is decided here so it can be tested without
// a DOM.

import type { Agent } from './agentApi'
import type { AgentGroup } from './agentGroups'

export type GroupPlacement = 'before' | 'after'

/**
 * The sidebar's drag feel matches the artifact library's (see
 * nanoartifacts/web/src/app.tsx): hold this long before the press becomes a
 * drag, and give up the hold as soon as the pointer wanders past the slop.
 */
export const HOLD_MS = 350
export const HOLD_SLOP_PX = 6
/** How long the click that follows a drag is swallowed. */
export const CLICK_SUPPRESS_MS = 300

/** Whether the press has wandered far enough to stop being a long press. */
export function holdCancelled(startX: number, startY: number, x: number, y: number): boolean {
  return Math.abs(x - startX) > HOLD_SLOP_PX || Math.abs(y - startY) > HOLD_SLOP_PX
}

/** Which side of a header the pointer is on. */
export function groupPlacement(pointerY: number, top: number, height: number): GroupPlacement {
  return pointerY < top + height / 2 ? 'before' : 'after'
}

export type AgentDropTarget = {
  overID: string
  overAgentID: string | null
  placement: GroupPlacement
}

export type GroupDropTarget = {
  overID: string
  placement: GroupPlacement
}

/**
 * Where an agent dropped at the pointer lands.
 *
 * A row is a two-way edge (before / after its own midpoint); the header or the
 * empty space of a section means "the end of this group" — the third placement,
 * which the sidebar shows as the whole section highlighted. The dragged row is
 * never its own target, so letting go where it started changes nothing.
 */
export function agentDropTarget(
  draggedID: string,
  sectionID: string,
  overRowID: string | null,
  pointerY: number,
  rowTop: number,
  rowHeight: number,
): AgentDropTarget | null {
  if (overRowID === draggedID) {
    return null
  }
  if (overRowID === null) {
    return { overID: sectionID, overAgentID: null, placement: 'after' }
  }
  return {
    overID: sectionID,
    overAgentID: overRowID,
    placement: groupPlacement(pointerY, rowTop, rowHeight),
  }
}

/** Where a group dropped on a section lands: before or after the whole section. */
export function groupDropTarget(
  draggedID: string,
  sectionID: string,
  pointerY: number,
  sectionTop: number,
  sectionHeight: number,
): GroupDropTarget | null {
  if (sectionID === draggedID) {
    return null
  }
  return { overID: sectionID, placement: groupPlacement(pointerY, sectionTop, sectionHeight) }
}

/** The text a drag ghost carries: the name the row already shows. */
export function ghostLabel(kind: string, id: string, agents: readonly Agent[], groups: readonly AgentGroup[]): string {
  if (kind === 'agent') {
    const agent = agents.find((item) => item.id === id)
    return agent ? agent.display_name || agent.id : ''
  }
  if (kind === 'group') {
    return groups.find((group) => group.id === id)?.name ?? ''
  }
  return ''
}

/**
 * The id order after moving `movingID` next to `overID`.
 *
 * `overID` missing (or no longer in the list) means the end. The input array is
 * never mutated — the caller keeps it as the rollback reference.
 */
export function insertID(
  ids: readonly string[],
  movingID: string,
  overID: string | null,
  placement: GroupPlacement,
): string[] {
  const rest = ids.filter((id) => id !== movingID)
  const target = overID === null ? -1 : rest.indexOf(overID)
  if (target < 0) {
    return [...rest, movingID]
  }
  const at = placement === 'before' ? target : target + 1
  return [...rest.slice(0, at), movingID, ...rest.slice(at)]
}

/**
 * Moves `activeID` next to `overID` and renumbers positions.
 *
 * Returns null when nothing would change (same group, unknown id, or a drop
 * that leaves the order intact), so the caller does not issue a pointless
 * request.
 */
export function moveGroupOrder(
  groups: AgentGroup[],
  activeID: string,
  overID: string,
  placement: GroupPlacement,
): AgentGroup[] | null {
  if (activeID === overID) {
    return null
  }
  const active = groups.find((group) => group.id === activeID)
  if (!active) {
    return null
  }
  const rest = groups.filter((group) => group.id !== activeID)
  const target = rest.findIndex((group) => group.id === overID)
  if (target < 0) {
    return null
  }
  const insertAt = placement === 'before' ? target : target + 1
  const next = [...rest.slice(0, insertAt), active, ...rest.slice(insertAt)]
  if (next.every((group, index) => group.id === groups[index].id)) {
    return null
  }
  return next.map((group, position) => ({ ...group, position }))
}
