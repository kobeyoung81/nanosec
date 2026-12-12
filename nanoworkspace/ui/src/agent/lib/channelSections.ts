// How the channel list is cut into the three places its rows can live.
//
// Pinned channels come first, then the work items, then one folder for the
// agent-to-agent direct messages. The cut is a pure function so the page keeps
// one description of it and the invariants can be held by tests without a DOM.

import type { Pin } from './agentPins'

export type ChannelLike = { id: string; dm?: boolean }

export type ChannelSections<T> = {
  pinned: T[] // pinned channels, in pin order
  rest: T[] // channels that are neither pinned nor a direct message
  dms: T[] // every direct message, in the order the list handed them over
}

/**
 * Cuts `rows` into pinned channels, work items, and direct messages.
 *
 * A direct message stays in `dms` even when a pin names it: the folder is the
 * only place a DM may appear, and nothing here may rewrite the pin list — saving
 * a filtered list would drop the user's older DM pins for good. A row without
 * the `dm` flag is shown as a channel: a missing flag must not hide a
 * conversation, and a group with exactly two members is not a DM either.
 */
export function channelSections<T extends ChannelLike>(rows: T[], pins: Pin[]): ChannelSections<T> {
  const byID = new Map(rows.map((row) => [row.id, row]))
  const pinnedIDs = new Set(pins.filter((pin) => pin.kind === 'channel').map((pin) => pin.id))
  const pinned: T[] = []
  for (const pin of pins) {
    const row = pin.kind === 'channel' ? byID.get(pin.id) : undefined
    if (row && row.dm !== true) pinned.push(row)
  }
  const rest = rows.filter((row) => row.dm !== true && !pinnedIDs.has(row.id))
  const dms = rows.filter((row) => row.dm === true)
  return { pinned, rest, dms }
}
