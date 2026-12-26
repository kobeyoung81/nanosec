// The projection's geometry: column order, spacing, and the orthogonal routes.
//
// These are the numbers the picture is drawn from. The package has no DOM, so
// the assertions run on the layout object itself: where the boxes sit, which
// grid lines the routes use, how far apart two parallel lines stay and where
// each arrow lands.

import { describe, expect, it } from 'vitest'
import { buildGraph, type GraphTask, type GraphTransition } from './buGraph'
import { fitScale, layoutGraph, type GraphLayout, type GraphPoint } from './buGraphLayout'

// S-1: the five-task flow — two tasks in 甲, two in 乙, one in 丙, a back edge
// into 甲 and a pair of parallel transitions a2→b2.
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

// S-2: one role, two tasks — 准备 above 提交.
const S2_TASKS: GraphTask[] = [
  { key: 'prep', title: '准备', role: '甲' },
  { key: 'submit', title: '提交', role: '甲' },
]
const S2_TRANSITIONS: GraphTransition[] = [
  { id: 's1', from: 'prep', to: 'submit' },
  { id: 's2', from: 'submit', to: '$end' },
]

// S-4: four roles, ten tasks, three per column at most.
const S4_TASKS: GraphTask[] = [
  { key: 'a1', title: 'A1', role: 'A' }, { key: 'a2', title: 'A2', role: 'A' }, { key: 'a3', title: 'A3', role: 'A' },
  { key: 'b1', title: 'B1', role: 'B' }, { key: 'b2', title: 'B2', role: 'B' }, { key: 'b3', title: 'B3', role: 'B' },
  { key: 'c1', title: 'C1', role: 'C' }, { key: 'c2', title: 'C2', role: 'C' }, { key: 'c3', title: 'C3', role: 'C' },
  { key: 'd1', title: 'D1', role: 'D' },
]
const S4_TRANSITIONS: GraphTransition[] = [
  { id: 'e1', from: 'a1', to: 'b1' },
  { id: 'e2', from: 'a1', to: 'c1' },
  { id: 'e3', from: 'a2', to: 'b2' },
  { id: 'e4', from: 'a2', to: 'c2' },
  { id: 'e5', from: 'a3', to: 'b3' },
  { id: 'e6', from: 'a3', to: 'c3' },
  { id: 'e7', from: 'b1', to: 'c1' },
  { id: 'e8', from: 'b2', to: 'c2' },
  { id: 'e9', from: 'c1', to: 'd1' },
]

// S-7: a cycle — p1→q1, p2→q1, q1→p2 and one end transition.
const S7_TASKS: GraphTask[] = [
  { key: 'p1', title: 'P1', role: '甲' },
  { key: 'p2', title: 'P2', role: '甲' },
  { key: 'q1', title: 'Q1', role: '乙' },
]
const S7_TRANSITIONS: GraphTransition[] = [
  { id: 'k1', from: 'p1', to: 'q1' },
  { id: 'k2', from: 'p2', to: 'q1' },
  { id: 'k3', from: 'q1', to: 'p2' },
  { id: 'k4', from: 'q1', to: '$end' },
]

function layoutOf(tasks: GraphTask[], transitions: GraphTransition[]) {
  const graph = buildGraph(tasks, transitions)
  return { graph, layout: layoutGraph(graph) }
}

const S1 = layoutOf(S1_TASKS, S1_TRANSITIONS)
const S2 = layoutOf(S2_TASKS, S2_TRANSITIONS)
const S4 = layoutOf(S4_TASKS, S4_TRANSITIONS)
const S7 = layoutOf(S7_TASKS, S7_TRANSITIONS)

/** distance travelled along the polyline to its far end. */
function lengthOf(points: GraphPoint[]): number {
  let total = 0
  for (let i = 1; i < points.length; i++) {
    total += Math.abs(points[i].x - points[i - 1].x) + Math.abs(points[i].y - points[i - 1].y)
  }
  return total
}

/** at returns the point `at` pixels along the polyline from its start. */
function at(points: GraphPoint[], along: number): GraphPoint {
  let left = along
  for (let i = 1; i < points.length; i++) {
    const a = points[i - 1]
    const b = points[i]
    const len = Math.abs(b.x - a.x) + Math.abs(b.y - a.y)
    if (left <= len) {
      const t = len === 0 ? 0 : left / len
      return { x: a.x + (b.x - a.x) * t, y: a.y + (b.y - a.y) * t }
    }
    left -= len
  }
  return points[points.length - 1]
}

/** sample walks the polyline every `step` pixels and returns those points. */
function sample(points: GraphPoint[], step: number, from = 0, to = Infinity): GraphPoint[] {
  const total = lengthOf(points)
  const end = Math.min(total, to)
  const out: GraphPoint[] = []
  for (let d = from; d <= end + 1e-9; d += step) out.push(at(points, d))
  return out
}

/** trimmed drops `by` pixels at both ends of the polyline. */
function trimmed(points: GraphPoint[], by: number): GraphPoint[] {
  return sample(points, 1, by, lengthOf(points) - by)
}

function gap(a: GraphPoint, b: GraphPoint): number {
  return Math.hypot(a.x - b.x, a.y - b.y)
}

function nearest(a: GraphPoint, points: GraphPoint[]): number {
  let best = Infinity
  for (const point of points) best = Math.min(best, gap(a, point))
  return best
}

function routeOf(layout: GraphLayout, edgeId: string) {
  const route = layout.routes.find((r) => r.edgeId === edgeId)
  if (!route) throw new Error(`no route for ${edgeId}`)
  return route
}

function boxOf(layout: GraphLayout, key: string) {
  const box = layout.boxes.find((b) => b.key === key)
  if (!box) throw new Error(`no box for ${key}`)
  return box
}

describe('columns follow role order and centre their headers', () => {
  it('lays one column per role, in graph role order, with centred headers', () => {
    expect(S1.layout.columns.map((c) => c.role)).toEqual(['甲', '乙', '丙'])
    expect(S4.layout.columns.map((c) => c.role)).toEqual(['A', 'B', 'C', 'D'])
    for (const layout of [S1.layout, S2.layout, S4.layout, S7.layout]) {
      const centres = new Map<number, number[]>()
      for (const box of layout.boxes) {
        const list = centres.get(box.roleIndex) ?? []
        list.push(box.x + box.w / 2)
        centres.set(box.roleIndex, list)
      }
      for (const column of layout.columns) {
        const list = centres.get(column.index) ?? []
        expect(Math.max(...list) - Math.min(...list)).toBeLessThanOrEqual(2)
        expect(Math.abs(column.headerX - (column.x + column.width / 2))).toBeLessThanOrEqual(8)
      }
      for (let c = 0; c + 1 < layout.columns.length; c++) {
        expect(layout.columns[c].x + 132).toBeLessThan(layout.columns[c + 1].x)
      }
    }
  })
})

describe('tasks stack top-down inside a column with a gap', () => {
  it('leaves a gap between boxes and never overlaps two of them', () => {
    const a1 = boxOf(S1.layout, 'a1')
    const a2 = boxOf(S1.layout, 'a2')
    expect(a1.y).toBe(42)
    expect(a1.y + 30 + 8).toBeLessThanOrEqual(a2.y)
    expect(a1.y).toBeLessThan(a2.y)

    for (const layout of [S1.layout, S2.layout, S4.layout, S7.layout]) {
      for (let i = 0; i < layout.boxes.length; i++) {
        for (let j = i + 1; j < layout.boxes.length; j++) {
          const a = layout.boxes[i]
          const b = layout.boxes[j]
          const apartX = a.x + a.w <= b.x || b.x + b.w <= a.x
          const apartY = a.y + a.h <= b.y || b.y + b.h <= a.y
          expect(apartX || apartY, `${a.key} vs ${b.key}`).toBe(true)
        }
      }
    }

    expect(boxOf(S2.layout, 'prep').y).toBeLessThan(boxOf(S2.layout, 'submit').y)
  })
})

describe('routes avoid every task node outside the endpoint zones', () => {
  it('keeps every sampled point off the boxes and starts/ends on the border', () => {
    const layout = S1.layout
    expect(layout.routes).toHaveLength(7)
    expect(layout.routes.some((r) => r.to === '$end')).toBe(false)

    for (const route of layout.routes) {
      const total = lengthOf(route.points)
      for (let d = 0; d <= total; d += 4) {
        if (d <= 6 || total - d <= 6) continue
        const point = at(route.points, d)
        for (const box of layout.boxes) {
          const hit =
            point.x > box.x - 4 &&
            point.x < box.x + box.w + 4 &&
            point.y > box.y - 4 &&
            point.y < box.y + box.h + 4
          expect(hit, `${route.edgeId} ${JSON.stringify(point)} hits ${box.key}`).toBe(false)
        }
      }
      // every segment is axis aligned
      for (let i = 1; i < route.points.length; i++) {
        const sameX = route.points[i].x === route.points[i - 1].x
        const sameY = route.points[i].y === route.points[i - 1].y
        expect(sameX || sameY, `${route.edgeId} segment ${i}`).toBe(true)
      }
      // the first point sits on the source border, the last just outside the target
      const source = boxOf(layout, route.from)
      const target = boxOf(layout, route.to)
      const first = route.points[0]
      const last = route.points[route.points.length - 1]
      const onSource =
        (first.x === source.x || first.x === source.x + source.w) &&
        first.y >= source.y && first.y <= source.y + source.h
      expect(onSource, `${route.edgeId} starts on the source border`).toBe(true)
      const nearTarget = Math.min(
        Math.abs(last.x - target.x),
        Math.abs(last.x - (target.x + target.w)),
      )
      expect(nearTarget, `${route.edgeId} ends near the target border`).toBeGreaterThan(0)
      expect(nearTarget, `${route.edgeId} ends near the target border`).toBeLessThanOrEqual(6)
    }
  })
})

describe('shared source, shared target and same-pair edges stay 4px apart', () => {
  it('separates the lines that leave together, land together or share both ends', () => {
    const layout = S1.layout
    const t1 = routeOf(layout, 't1')
    const t2 = routeOf(layout, 't2')
    expect(gap(at(t1.points, 12), at(t2.points, 12))).toBeGreaterThanOrEqual(4)

    const t4 = routeOf(layout, 't4')
    const t5 = routeOf(layout, 't5')
    const back = (route: { points: GraphPoint[] }) => at(route.points, lengthOf(route.points) - 12)
    expect(gap(back(t4), back(t5))).toBeGreaterThanOrEqual(4)

    // a2→b2 leaves twice: the two lines are 6px apart at their ports and stay
    // parallel. The run is 22px long, so trimming 12px at both ends leaves
    // nothing to sample; the separation is measured point-for-point instead.
    const t6 = routeOf(layout, 't6')
    const t7 = routeOf(layout, 't7')
    expect(t7.points[0].y - t6.points[0].y).toBe(6)
    expect(t7.points[t7.points.length - 1].y - t6.points[t6.points.length - 1].y).toBe(6)
    const total6 = lengthOf(t6.points)
    for (let d = 0; d <= total6; d += 1) {
      expect(gap(at(t6.points, d), at(t7.points, d))).toBeGreaterThanOrEqual(4)
    }
    const t6Trimmed = trimmed(t6.points, 12)
    const t7Trimmed = trimmed(t7.points, 12)
    if (t6Trimmed.length > 0 && t7Trimmed.length > 0) {
      for (const point of t6Trimmed) expect(nearest(point, t7Trimmed)).toBeGreaterThanOrEqual(4)
    }

    // any two routes, their middles, never run closer than 2px for more than 8px
    for (const { layout: current } of [S1, S2, S7]) {
      for (let i = 0; i < current.routes.length; i++) {
        for (let j = i + 1; j < current.routes.length; j++) {
          const a = trimmed(current.routes[i].points, 12)
          const b = trimmed(current.routes[j].points, 12)
          if (a.length === 0 || b.length === 0) continue
          let run = 0
          let worst = 0
          for (const point of a) {
            if (nearest(point, b) < 2) {
              run += 1
              worst = Math.max(worst, run)
            } else run = 0
          }
          expect(worst, `${current.routes[i].edgeId} vs ${current.routes[j].edgeId}`).toBeLessThanOrEqual(8)
        }
      }
    }
  })
})

describe('routes stay on the row seams rather than detouring around the canvas', () => {
  it('keeps the seven S-1 routes under 700px in total', () => {
    // The row seam lanes sit between the rows. Without them a route has to go
    // over the top lane or under the bottom lane: same endpoints, ~80px longer.
    const total = S1.layout.routes.reduce((sum, route) => sum + lengthOf(route.points), 0)
    expect(total).toBeLessThanOrEqual(700)
  })
})

describe('every task edge ends in an arrow just outside the target border', () => {
  it('places the arrow tip perpendicular to the target edge, inside the canvas', () => {
    const layout = S1.layout
    expect(layout.routes).toHaveLength(7)
    for (const route of layout.routes) {
      const target = boxOf(layout, route.to)
      const tip = route.arrow
      const outside =
        tip.x < target.x || tip.x > target.x + target.w || tip.y < target.y || tip.y > target.y + target.h
      expect(outside, `${route.edgeId} arrow outside the box`).toBe(true)
      const edge = tip.x < target.x ? Math.abs(tip.x - target.x) : Math.abs(tip.x - (target.x + target.w))
      expect(edge, `${route.edgeId} arrow distance`).toBeGreaterThan(0)
      expect(edge, `${route.edgeId} arrow distance`).toBeLessThanOrEqual(6)
      expect(edge, `${route.edgeId} arrow gap`).toBe(2)
      expect(tip.dir).toBe(tip.x < target.x ? 'right' : 'left')
      expect(tip.x).toBeGreaterThanOrEqual(0)
      expect(tip.x).toBeLessThanOrEqual(layout.width)
      expect(tip.y).toBeGreaterThanOrEqual(0)
      expect(tip.y).toBeLessThanOrEqual(layout.height)
      // the last segment approaches the target edge square-on (horizontal)
      const last = route.points[route.points.length - 1]
      const before = route.points[route.points.length - 2]
      expect(last.y).toBe(before.y)
      expect(last.x).toBe(tip.x)
      expect(last.y).toBe(tip.y)
    }
  })
})

describe('S-1 counts', () => {
  it('turns five tasks and eight edges into five boxes and seven routes', () => {
    expect(S1.layout.boxes).toHaveLength(5)
    expect(S1.graph.edges).toHaveLength(8)
    expect(S1.layout.routes).toHaveLength(7)
  })
})

describe('single role stacks in one column', () => {
  it('keeps both tasks in the single column, one above the other', () => {
    expect(S2.layout.columns).toHaveLength(1)
    expect(S2.layout.boxes).toHaveLength(2)
    expect(S2.layout.boxes.map((b) => b.key)).toEqual(['prep', 'submit'])
    expect(boxOf(S2.layout, 'prep').y).toBeLessThan(boxOf(S2.layout, 'submit').y)
  })
})

describe('cycle keeps each task once and draws each task edge', () => {
  it('does not duplicate a box and routes the three task edges', () => {
    const keys = S7.layout.boxes.map((b) => b.key)
    expect(new Set(keys).size).toBe(3)
    expect(keys).toHaveLength(3)
    expect(S7.layout.routes).toHaveLength(3)
    expect(S7.layout.routes.map((r) => `${r.from}->${r.to}`).sort()).toEqual(['p1->q1', 'p2->q1', 'q1->p2'])
    expect(S7.graph.edges).toHaveLength(4)
  })
})

describe('four-role ten-task flow fits the 1280 viewport', () => {
  it('sizes the canvas so the initial scale keeps names at 10px or more', () => {
    expect(S4.layout.width).toBe(632)
    expect(S4.layout.height).toBe(188)
    expect(fitScale(646, 632)).toBeCloseTo(0.9937, 4)
    // a vertical scrollbar takes 15px: still readable
    expect(fitScale(631, 632)).toBeGreaterThanOrEqual(0.92)
    expect(11 * fitScale(646, 632)).toBeGreaterThanOrEqual(10)
    const rightmost = Math.max(...S4.layout.boxes.map((b) => b.x + b.w))
    expect(rightmost).toBe(616)
    expect(rightmost).toBeLessThanOrEqual(S4.layout.width)
    // one zoom step in widens the drawing
    expect(1.1 * fitScale(646, 632)).toBeGreaterThan(fitScale(646, 632))
  })
})

describe('graph size formulas', () => {
  it('derives the canvas from the role and row counts', () => {
    for (const { layout, graph } of [S1, S2, S4, S7]) {
      const roles = graph.roles.length
      expect(layout.width).toBe(2 * 16 + roles * 132 + (roles - 1) * 24)
      expect(layout.height).toBe(2 * 16 + 26 + graph.maxPerRole * (30 + 20) - 20)
      for (const column of layout.columns) {
        expect(column.x).toBe(16 + column.index * (132 + 24))
        expect(column.headerY).toBe(42 - 8)
      }
      for (const box of layout.boxes) {
        expect(box.y).toBe(42 + box.index * (30 + 20))
      }
    }
    expect(S1.layout.width).toBe(476)
    expect(S1.layout.height).toBe(138)
    expect(S2.layout.width).toBe(164)
    expect(S7.layout.width).toBe(320)
  })

  it('returns an empty layout for an empty graph without throwing', () => {
    const empty = layoutGraph({ nodes: [], edges: [], roles: [], maxPerRole: 0 })
    expect(empty.columns).toEqual([])
    expect(empty.boxes).toEqual([])
    expect(empty.routes).toEqual([])
    expect(empty.width).toBe(32)
    expect(empty.height).toBe(58)
  })
})
