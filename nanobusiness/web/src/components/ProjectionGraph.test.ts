// The projection renders server-side: `react-dom/server` needs no DOM, so the
// markup the browser would receive is asserted directly — the column headers,
// the marker, the node labels and the empty state.

import { createElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import type { GraphTask, GraphTransition } from '../lib/buGraph'
import type { PanelContext } from '../contract'
import { ProjectionGraph } from './ProjectionGraph'

const S1_TASKS: GraphTask[] = [
  { key: 'a1', title: 'A1 采集', role: '甲' },
  { key: 'a2', title: 'A2 设计', role: '甲' },
  { key: 'b1', title: 'B1 实现', role: '乙' },
  { key: 'b2', title: 'B2 评审', role: '乙' },
  { key: 'q1', title: 'Q1 验收', role: '丙' },
]
const S1_TRANSITIONS: GraphTransition[] = [
  { id: 't1', from: 'a1', to: 'b1' },
  { id: 't2', from: 'a1', to: 'q1' },
  { id: 't3', from: 'b2', to: 'q1' },
  { id: 't4', from: 'q1', to: 'a2' },
  { id: 't5', from: 'b1', to: 'a2' },
  { id: 't6', from: 'a2', to: 'b2' },
  { id: 't7', from: 'a2', to: 'b2' },
  { id: 't8', from: 'b2', to: '$end' },
]

const ctx = {
  t: (key: string, options?: Record<string, unknown>) =>
    key === 'bu.console.graphHint' ? `${options?.nodes} 个节点 · ${options?.edges} 条边 · 只读` : key,
  ui: {
    Badge: ({ children }: { children?: ReactNode }) => createElement('span', { 'data-badge': '' }, children),
    EmptyState: ({ title, description }: { title?: string; description?: string }) =>
      createElement('div', { 'data-empty-state': '' }, `${title}|${description}`),
  },
} as unknown as PanelContext

const source = readFileSync(fileURLToPath(new URL('./ProjectionGraph.tsx', import.meta.url)), 'utf8')

function render(tasks: GraphTask[], transitions: GraphTransition[]): string {
  return renderToStaticMarkup(
    createElement(ProjectionGraph, {
      ctx,
      tasks,
      transitions,
      workflow: 'wf1',
      workflowName: '交付流程',
    }),
  )
}

const markup = render(S1_TASKS, S1_TRANSITIONS)

describe('column headers are centred and use the role colour', () => {
  it('draws one centred header per role with its palette class', () => {
    const headers = [...markup.matchAll(/<text[^>]*data-graph-role="([^"]+)"[^>]*>/g)]
    expect(headers).toHaveLength(3)
    expect(headers.map((match) => match[1])).toEqual(['甲', '乙', '丙'])
    headers.forEach((match, index) => {
      expect(match[0]).toContain('text-anchor="middle"')
      expect(match[0]).toContain(`class="bu-role-label bu-role-${index + 1}"`)
    })
  })
})

describe('edges use the edge colour, one marker end each, no opacity', () => {
  it('draws one routed path per task transition and a filled arrow marker', () => {
    const edges = [...markup.matchAll(/<path[^>]*data-graph-edge="([^"]+)"[^>]*>/g)]
    expect(edges).toHaveLength(7)
    for (const edge of edges) {
      expect(edge[0]).toContain('class="bu-edge"')
      expect(edge[0]).toContain('marker-end="url(#bu-arrow)"')
    }
    expect(markup).toContain('<marker id="bu-arrow"')
    expect(markup).toContain('class="bu-arrow-tip"')
    expect(markup).not.toContain('opacity="0.45"')
    // the old curves are gone: every route is a polyline of straight runs
    expect(markup).not.toMatch(/<path[^>]*d="M[\d.]+,[\d.]+ C/)
  })
})

describe('title, counts and zoom buttons remain', () => {
  it('keeps the title row, the hint counts and the three zoom buttons', () => {
    expect(markup).toContain('data-graph-title=""')
    expect(markup).toContain('交付流程')
    expect(markup).toContain('5 个节点 · 8 条边 · 只读')
    for (const zoom of ['out', 'reset', 'in']) {
      expect(markup).toContain(`data-graph-zoom="${zoom}"`)
    }
    expect(markup).toContain('data-bu-graph=""')
  })
})

describe('pick bar keeps its data hook', () => {
  it('renders the picked task name first and its key after', () => {
    expect(source).toContain('data-graph-picked={pickedTask.key}')
    expect(source).toContain('labelOf(pickedTask.title, pickedTask.key)')
    expect(source).toContain('<span className="font-mono text-xs text-muted-foreground">{pickedTask.key}</span>')
    const bar = source.slice(source.indexOf('data-graph-picked='))
    expect(bar.indexOf('text-sm font-medium')).toBeGreaterThan(-1)
    expect(bar.indexOf('text-sm font-medium')).toBeLessThan(bar.indexOf('font-mono text-xs'))
    // the interaction is the click handler on the node group
    expect(source).toContain('onClick={() => setPicked(box.key)}')
  })
})

describe('node text puts the name before the key', () => {
  it('renders the task name before its key inside every node group', () => {
    const groups = [...markup.matchAll(/<g[^>]*data-graph-node="([^"]+)"[^>]*>([\s\S]*?)<\/g>/g)]
    expect(groups).toHaveLength(5)
    for (const group of groups) {
      const nameAt = group[2].indexOf('class="bu-node-name"')
      const keyAt = group[2].indexOf('class="bu-node-key"')
      expect(nameAt, `${group[1]} has a name`).toBeGreaterThan(-1)
      expect(keyAt, `${group[1]} has a key`).toBeGreaterThan(nameAt)
    }
    // a2 shows the name, not the key, as its visible label
    const a2 = groups.find((group) => group[1] === 'a2')
    expect(a2?.[2]).toContain('A2 设计')
    expect(a2?.[2]).toContain('class="bu-node bu-role-1"')
  })
})

describe('empty workflow keeps the empty state and renders no svg', () => {
  it('shows the empty state title and draws no canvas', () => {
    const empty = render([], [])
    expect(empty).toContain('bu.console.graphEmpty')
    expect(empty).toContain('data-empty-state')
    expect(empty).not.toContain('<svg')
  })
})
