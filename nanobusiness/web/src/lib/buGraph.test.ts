import { describe, expect, it } from 'vitest'

import { buildGraph } from './buGraph'

const tasks = [
  { key: 'R1', title: '接收', role: '产品' },
  { key: 'R2', title: '评审', role: '评审' },
  { key: 'T1', title: '编码', role: '工程师' },
  { key: 'T2', title: '测试', role: '工程师' },
]

describe('buildGraph', () => {
  it('ranks each task by longest distance from an entry', () => {
    const graph = buildGraph(tasks, [
      { id: 't1', from: 'R1', to: 'R2' },
      { id: 't2', from: 'R2', to: 'T1' },
      { id: 't3', from: 'T1', to: 'T2' },
    ])
    const level = Object.fromEntries(graph.nodes.map((n) => [n.key, n.level]))
    expect(level).toEqual({ R1: 0, R2: 1, T1: 2, T2: 3 })
    expect(graph.edges).toHaveLength(3)
  })

  it('groups tasks into one lane per role, in execution order', () => {
    const graph = buildGraph(tasks, [
      { id: 't1', from: 'R1', to: 'R2' },
      { id: 't2', from: 'R2', to: 'T1' },
      { id: 't3', from: 'T1', to: 'T2' },
    ])
    expect(graph.roles).toEqual(['产品', '评审', '工程师'])
    expect(graph.maxPerRole).toBe(2)
    expect(graph.nodes.find((n) => n.key === 'T2')?.index).toBe(1)
  })

  it('does not cap the ranking at eight levels', () => {
    const chain = Array.from({ length: 12 }, (_, i) => ({ key: `K${i}`, title: `步骤 ${i}`, role: '工程师' }))
    const edges = chain.slice(1).map((t, i) => ({ id: `e${i}`, from: chain[i].key, to: t.key }))
    const graph = buildGraph(chain, edges)
    const levels = new Set(graph.nodes.map((n) => n.level))
    expect(levels.size).toBeGreaterThanOrEqual(10)
    expect(Math.max(...levels)).toBe(11)
  })

  it('keeps a revise edge instead of dropping the node', () => {
    const graph = buildGraph(tasks, [
      { id: 't1', from: 'R1', to: 'R2' },
      { id: 't2', from: 'R2', to: 'R1' },
    ])
    expect(graph.nodes).toHaveLength(4)
    expect(graph.edges).toHaveLength(2)
    for (const node of graph.nodes) expect(node.level).toBeGreaterThanOrEqual(0)
  })

  it('ignores edges to unknown tasks and keeps $end out of the nodes', () => {
    const graph = buildGraph(tasks, [
      { id: 't1', from: 'R1', to: 'T1' },
      { id: 't2', from: 'T1', to: '$end' },
      { id: 't3', from: 'ghost', to: 'R2' },
    ])
    expect(graph.edges).toHaveLength(2)
    expect(graph.nodes.map((n) => n.key)).not.toContain('$end')
  })
})
