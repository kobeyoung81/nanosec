// Pinned objects are the sidebar's first section.
//
// The list belongs to the account (portal_agent_pins), not to this browser, so a
// second device sees the same order. One list holds both kinds — an agent and a
// channel — because they share the sidebar: the kind is what tells the row which
// surface it opens.

import { fetchJson, putJson, USER_API_BASE } from './api'
import type { Agent } from './agentApi'

/** How many conversation rows one inline expansion shows. */
export const INLINE_SESSION_ROWS = 3

export type PinKind = 'agent' | 'channel'

/** One pinned object. The pair is the identity: an agent and a channel may share
 *  an id by accident, and the sidebar must not treat them as the same row. */
export type Pin = { kind: PinKind; id: string }

const pinKey = (kind: PinKind, id: string) => `${kind}:${id}`

export async function listAgentPins(): Promise<Pin[]> {
  const body = await fetchJson<{ items?: Pin[] }>('/agent-pins', USER_API_BASE)
  return (body.items ?? []).filter((pin) => pin?.id)
}

/** Replaces the pinned order and answers what the portal stored. */
export async function setAgentPins(pins: Pin[]): Promise<Pin[]> {
  const body = await putJson<{ items?: Pin[] }>('/agent-pins', { items: pins }, USER_API_BASE)
  return (body.items ?? []).filter((pin) => pin?.id)
}

/**
 * The pinned agents in pin order. A pin whose agent is gone (deleted elsewhere, a
 * stale answer) is dropped rather than rendered as a dangling row.
 */
export function pinnedAgents(agents: Agent[], pins: Pin[]): Agent[] {
  const byID = new Map(agents.map((agent) => [agent.id, agent]))
  const out: Agent[] = []
  for (const pin of pins) {
    if (pin.kind !== 'agent') continue
    const agent = byID.get(pin.id)
    if (agent) {
      out.push(agent)
    }
  }
  return out
}

/** The pinned channels in pin order; an id the caller can no longer read is dropped. */
export function pinnedChannels<T extends { id: string }>(channels: T[], pins: Pin[]): T[] {
  const byID = new Map(channels.map((channel) => [channel.id, channel]))
  const out: T[] = []
  for (const pin of pins) {
    if (pin.kind !== 'channel') continue
    const channel = byID.get(pin.id)
    if (channel) {
      out.push(channel)
    }
  }
  return out
}

/**
 * The agents left for the work-items section. A pinned agent appears once, at the
 * top: keeping it in its group as well would render the same object twice and make
 * the sidebar's count disagree with the number of agents.
 */
export function withoutPinned(agents: Agent[], pins: Pin[]): Agent[] {
  const pinned = new Set(pins.filter((pin) => pin.kind === 'agent').map((pin) => pin.id))
  if (pinned.size === 0) {
    return agents
  }
  return agents.filter((agent) => !pinned.has(agent.id))
}

/** The channels left for their own section. */
export function channelsWithoutPinned<T extends { id: string }>(channels: T[], pins: Pin[]): T[] {
  const pinned = new Set(pins.filter((pin) => pin.kind === 'channel').map((pin) => pin.id))
  if (pinned.size === 0) {
    return channels
  }
  return channels.filter((channel) => !pinned.has(channel.id))
}

/** Whether one object is pinned. */
export function isPinned(pins: Pin[], kind: PinKind, id: string): boolean {
  return pins.some((pin) => pin.kind === kind && pin.id === id)
}

/** Adds or removes one object, keeping the existing order otherwise untouched. */
export function togglePin(pins: Pin[], kind: PinKind, id: string): Pin[] {
  if (isPinned(pins, kind, id)) {
    return pins.filter((pin) => !(pin.kind === kind && pin.id === id))
  }
  return [...pins, { kind, id }]
}

/** A stable DOM key for one pin. */
export function pinKeyOf(pin: Pin): string {
  return pinKey(pin.kind, pin.id)
}

/** The head of a conversation list: what the inline expansion renders. */
export function inlineSessions<T>(rows: T[], limit: number = INLINE_SESSION_ROWS): T[] {
  return rows.slice(0, limit)
}
