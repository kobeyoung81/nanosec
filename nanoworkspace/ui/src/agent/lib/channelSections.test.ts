import { describe, expect, it } from 'vitest'

import type { Pin } from './agentPins'
import { channelSections, type ChannelLike } from './channelSections'

function row(id: string, dm?: boolean): ChannelLike {
  return dm === undefined ? { id } : { id, dm }
}
const pin = (id: string): Pin => ({ kind: 'channel', id })
const ids = (rows: ChannelLike[]) => rows.map((one) => one.id)

// Every row lands in exactly one place, and a direct message never leaves its
// folder: the sidebar draws pinned channels, work items, then one DM group.
describe('channelSections', () => {
  it('answers pinned channels in pin order, and the rest as given', () => {
    const rows = [row('a'), row('b'), row('c')]
    const sections = channelSections(rows, [pin('c'), pin('a')])
    expect(ids(sections.pinned)).toEqual(['c', 'a'])
    expect(ids(sections.rest)).toEqual(['b'])
    expect(sections.dms).toEqual([])
  })

  it('keeps a pinned direct message in the DM group, not in the pinned list', () => {
    const rows = [row('a'), row('d', true)]
    const sections = channelSections(rows, [pin('d')])
    expect(ids(sections.pinned)).toEqual([])
    expect(ids(sections.dms)).toEqual(['d'])
  })

  it('leaves pinned channels out of the work items', () => {
    const rows = [row('a'), row('b')]
    const sections = channelSections(rows, [pin('a')])
    expect(ids(sections.rest)).toEqual(['b'])
  })

  it('ignores an agent pin on the channel list', () => {
    const rows = [row('a'), row('b', true)]
    const sections = channelSections(rows, [{ kind: 'agent', id: 'a' }])
    expect(ids(sections.pinned)).toEqual([])
    expect(ids(sections.rest)).toEqual(['a'])
    expect(ids(sections.dms)).toEqual(['b'])
  })

  it('drops a pin whose row is gone instead of failing', () => {
    const rows = [row('a')]
    const sections = channelSections(rows, [pin('gone')])
    expect(ids(sections.pinned)).toEqual([])
    expect(ids(sections.rest)).toEqual(['a'])
  })

  it('treats a row without the dm flag as a channel and a flagged one as a DM', () => {
    const rows = [row('y'), row('x', true)]
    const sections = channelSections(rows, [])
    expect(ids(sections.rest)).toEqual(['y'])
    expect(ids(sections.dms)).toEqual(['x'])
  })

  it('keeps every row exactly once across the three sections', () => {
    const rows = [row('a'), row('d1', true), row('b'), row('c'), row('d2', true)]
    const sections = channelSections(rows, [pin('c'), pin('a'), pin('gone')])
    const all = [...ids(sections.pinned), ...ids(sections.rest), ...ids(sections.dms)]
    expect(all.sort()).toEqual(ids(rows).sort())
    expect(new Set(all).size).toEqual(rows.length)
  })

  it('answers three empty arrays for an empty list', () => {
    const sections = channelSections([], [])
    expect(sections).toEqual({ pinned: [], rest: [], dms: [] })
  })

  it('keeps the list order inside the work items and the DM group', () => {
    const rows = [row('g1'), row('d1', true), row('g2'), row('d2', true), row('g3')]
    const sections = channelSections(rows, [])
    expect(ids(sections.rest)).toEqual(['g1', 'g2', 'g3'])
    expect(ids(sections.dms)).toEqual(['d1', 'd2'])
  })

  it('counts a mixed list without losing a row', () => {
    const rows = [row('a'), row('b'), row('d1', true), row('c'), row('d2', true)]
    const sections = channelSections(rows, [pin('b')])
    expect(sections.pinned).toHaveLength(1)
    expect(sections.rest).toHaveLength(2)
    expect(sections.dms).toHaveLength(2)
    expect(sections.pinned.length + sections.rest.length + sections.dms.length).toEqual(rows.length)
  })
})
