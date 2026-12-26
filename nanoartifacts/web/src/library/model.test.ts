import { describe, expect, it } from 'vitest'
import { canDeleteNode, filterNodes, hasChildren, needsTreeRefetch } from './model'
import type { Node } from '../api'

function node(partial: Partial<Node> & { id: string; kind: Node['kind'] }): Node {
  return {
    space_id: 's',
    parent_id: '',
    title: partial.id,
    artifact_id: '',
    position: 0,
    created_by: 'u1',
    created_at: '2026-11-18T00:00:00Z',
    updated_at: '2026-11-18T00:00:00Z',
    ...partial,
  } as Node
}

const tree: Node[] = [
  node({ id: 'root', kind: 'folder' }),
  node({ id: 'docs', kind: 'folder', parent_id: 'root' }),
  node({ id: 'doc', kind: 'document', parent_id: 'docs', artifact_id: 'a1' }),
  node({ id: 'empty', kind: 'folder' }),
]

describe('hasChildren', () => {
  it('finds direct children only', () => {
    expect(hasChildren(tree, 'root')).toBe(true)
    expect(hasChildren(tree, 'docs')).toBe(true)
    expect(hasChildren(tree, 'empty')).toBe(false)
    expect(hasChildren(tree, 'doc')).toBe(false)
  })
})

describe('canDeleteNode', () => {
  it('refuses a folder that still holds rows', () => {
    expect(canDeleteNode(tree, tree[0])).toBe(false)
    expect(canDeleteNode(tree, tree[1])).toBe(false)
  })

  it('allows an empty folder and any document', () => {
    expect(canDeleteNode(tree, tree[3])).toBe(true)
    expect(canDeleteNode(tree, tree[2])).toBe(true)
  })
})

describe('filterNodes', () => {
  const nodes = [
    node({ id: 'a', kind: 'document', title: 'Nano甲', position: 0 }),
    node({ id: 'b', kind: 'document', title: 'nano乙', position: 1 }),
    node({ id: 'c', kind: 'document', title: '丙', position: 2 }),
  ]

  it('filterNodes 匹配规则与清空恢复', () => {
    const upper = filterNodes(nodes, 'NANO')
    expect(upper.map((n) => n.id)).toEqual(['a', 'b'])
    expect(upper.some((n) => n.title === '丙')).toBe(false)
    expect(filterNodes(nodes, '').length).toBe(0)
    expect(filterNodes(nodes, '   ').length).toBe(0)
    expect(filterNodes(nodes, '无此词').length).toBe(0)
  })

  it('filterNodes 不改入参', () => {
    const before = nodes.map((n) => `${n.id}:${n.title}:${n.position}`).join('|')
    const out = filterNodes(nodes, 'nano')
    expect(out).not.toBe(nodes)
    expect(nodes.map((n) => `${n.id}:${n.title}:${n.position}`).join('|')).toBe(before)
  })
})

describe('needsTreeRefetch', () => {
  const a = node({ id: 'a', kind: 'document' })
  const b = node({ id: 'b', kind: 'document' })

  it('needsTreeRefetch 五条', () => {
    expect(needsTreeRefetch('b', [a], null, true)).toBe(true)
    expect(needsTreeRefetch('b', [b], null, true)).toBe(false)
    expect(needsTreeRefetch('b', [a], 'b', true)).toBe(false)
    expect(needsTreeRefetch('b', [a], null, false)).toBe(false)
    expect(needsTreeRefetch(undefined, [a], null, true)).toBe(false)
  })
})
