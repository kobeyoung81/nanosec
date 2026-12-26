// The projection's geometry: role columns, the boxes inside them and the
// orthogonal routes between them.
//
// This module is pure on purpose. The picture is the one thing on the page with
// real geometry — spacing, routing, arrow tips — and the package has no DOM to
// measure it in. Every number the drawing depends on is computed here and can
// be asserted on the numbers alone.
//
// One column per role, tasks stacked top-down inside it. An edge leaves its
// source box on a port, crosses a sparse orthogonal grid (three tracks in each
// column seam, three lanes in each row seam, one lane above and below the
// picture), avoids every box on the way and ends two pixels outside the box it
// targets.

import type { Graph } from './buGraph'

export type GraphPoint = { x: number; y: number }

export type GraphColumn = {
  role: string
  index: number
  x: number
  width: number
  headerX: number
  headerY: number
}

export type GraphBox = {
  key: string
  label: string
  role: string
  roleIndex: number
  index: number
  x: number
  y: number
  w: number
  h: number
}

export type GraphRoute = {
  edgeId: string
  from: string
  to: string
  points: GraphPoint[]
  arrow: { x: number; y: number; dir: 'left' | 'right' }
}

export type GraphLayout = {
  columns: GraphColumn[]
  boxes: GraphBox[]
  routes: GraphRoute[]
  width: number
  height: number
}

export const GRAPH = {
  NODE_W: 132,
  NODE_H: 30,
  COL_GAP: 24,
  ROW_GAP: 20,
  PAD: 16,
  HEAD_H: 26,
  PORT_GAP: 6,
  TRACK: [6, 12, 18] as const,
  LANE: [5, 10, 15] as const,
  TOP_LANE: 8,
  // Offset from the bottom edge: the bottom lane sits at height − BOTTOM_LANE.
  BOTTOM_LANE: 8,
  CLEARANCE: 4,
  ARROW_GAP: 2,
  TURN_COST: 30,
  SHARE_COST: 10000,
} as const

/** Y0 is the top of the first row; the header sits HEAD_H above it. */
export const Y0 = GRAPH.PAD + GRAPH.HEAD_H

/** The scale that makes `width` fit a box whose padding and border take 18px. */
export function fitScale(boxW: number, width: number): number {
  return boxW > 0 ? Math.min(1, (boxW - 18) / width) : 1
}

/** roleClass ties a column (or box) to its palette entry, wrapping at 8. */
export function roleClass(index: number): string {
  return `bu-role-${(index % 8) + 1}`
}

type Side = 'left' | 'right'
type Rect = { x1: number; y1: number; x2: number; y2: number }
type Seg = { axis: 'h' | 'v'; pos: number; a: number; b: number }

type Slot = { edgeId: string; peer: string; incoming: boolean; box: GraphBox; side: Side }

function sidesFor(fromRole: number, toRole: number): { src: Side; dst: Side } {
  if (toRole > fromRole) return { src: 'right', dst: 'left' }
  if (toRole < fromRole) return { src: 'left', dst: 'right' }
  // Same column: leave on the right and come back in on the right.
  return { src: 'right', dst: 'right' }
}

/** layoutGraph turns the ranked graph into columns, boxes and routed edges. */
export function layoutGraph(graph: Graph): GraphLayout {
  const { NODE_W, NODE_H, COL_GAP, ROW_GAP, PAD, HEAD_H } = GRAPH
  if (graph.nodes.length === 0) {
    return { columns: [], boxes: [], routes: [], width: 2 * PAD, height: 2 * PAD + HEAD_H }
  }
  const roleCount = graph.roles.length
  const width = 2 * PAD + roleCount * NODE_W + (roleCount - 1) * COL_GAP
  const height = 2 * PAD + HEAD_H + graph.maxPerRole * (NODE_H + ROW_GAP) - ROW_GAP
  const columns: GraphColumn[] = graph.roles.map((role, index) => {
    const x = PAD + index * (NODE_W + COL_GAP)
    return { role, index, x, width: NODE_W, headerX: x + NODE_W / 2, headerY: Y0 - 8 }
  })
  const roleIndex = new Map(graph.roles.map((role, index) => [role, index]))
  const boxes: GraphBox[] = graph.nodes.map((node) => {
    const column = roleIndex.get(node.role) ?? 0
    return {
      key: node.key,
      label: node.label,
      role: node.role,
      roleIndex: column,
      index: node.index,
      x: columns[column].x,
      y: Y0 + node.index * (NODE_H + ROW_GAP),
      w: NODE_W,
      h: NODE_H,
    }
  })
  return { columns, boxes, routes: routeEdges(graph, boxes, height), width, height }
}

/** routeEdges lays every task-to-task transition out on the orthogonal grid. */
function routeEdges(graph: Graph, boxes: GraphBox[], height: number): GraphRoute[] {
  const byKey = new Map(boxes.map((box) => [box.key, box]))
  const edges = graph.edges.filter((edge) => byKey.has(edge.from) && byKey.has(edge.to))
  if (edges.length === 0) return []

  // Ports are grouped per box side: an incoming and an outgoing edge on the
  // same side share one run of offsets, so they never sit on the same point.
  const groups = new Map<string, Slot[]>()
  const sides = new Map<string, { src: Side; dst: Side }>()
  for (const edge of edges) {
    const from = byKey.get(edge.from) as GraphBox
    const to = byKey.get(edge.to) as GraphBox
    const side = sidesFor(from.roleIndex, to.roleIndex)
    sides.set(edge.id, side)
    const out: Slot = { edgeId: edge.id, peer: edge.to, incoming: false, box: from, side: side.src }
    const inc: Slot = { edgeId: edge.id, peer: edge.from, incoming: true, box: to, side: side.dst }
    for (const entry of [out, inc]) {
      const id = `${entry.box.key}|${entry.side}`
      const list = groups.get(id)
      if (list) list.push(entry)
      else groups.set(id, [entry])
    }
  }
  const portY = new Map<string, number>()
  for (const list of groups.values()) {
    list.sort(
      (a, b) =>
        a.peer.localeCompare(b.peer) ||
        a.edgeId.localeCompare(b.edgeId) ||
        Number(b.incoming) - Number(a.incoming),
    )
    const n = list.length
    const gap = n <= 5 ? GRAPH.PORT_GAP : 24 / (n - 1)
    list.forEach((entry, i) => {
      const offset = (i - (n - 1) / 2) * gap
      portY.set(`${entry.box.key}|${entry.edgeId}|${entry.incoming ? 'dst' : 'src'}`, entry.box.y + entry.box.h / 2 + offset)
    })
  }

  const obstacles: Rect[] = boxes.map((box) => ({
    x1: box.x - GRAPH.CLEARANCE,
    y1: box.y - GRAPH.CLEARANCE,
    x2: box.x + box.w + GRAPH.CLEARANCE,
    y2: box.y + box.h + GRAPH.CLEARANCE,
  }))

  const xs = gridX(graph.roles.length)
  const used: Seg[] = []
  const routes: GraphRoute[] = []

  const ordered = [...edges].sort((a, b) => cmp(a.from, b.from) || cmp(a.to, b.to) || cmp(a.id, b.id))
  for (const edge of ordered) {
    const from = byKey.get(edge.from) as GraphBox
    const to = byKey.get(edge.to) as GraphBox
    const side = sides.get(edge.id) as { src: Side; dst: Side }
    const srcY = portY.get(`${edge.from}|${edge.id}|src`) as number
    const dstY = portY.get(`${edge.to}|${edge.id}|dst`) as number
    const srcX = side.src === 'right' ? from.x + from.w : from.x
    const dstX = side.dst === 'left' ? to.x - GRAPH.ARROW_GAP : to.x + to.w + GRAPH.ARROW_GAP
    const srcGatewayX = side.src === 'right' ? from.x + from.w + 6 : from.x - 6
    const dstGatewayX = side.dst === 'left' ? to.x - 6 : to.x + to.w + 6

    const ys = gridY(graph.maxPerRole, height, srcY, dstY)
    const path = orthoRoute(xs, ys, srcGatewayX, srcY, dstGatewayX, dstY, obstacles, used)
    const points = simplify([
      { x: srcX, y: srcY },
      ...path,
      { x: dstX, y: dstY },
    ])
    used.push(...segmentsOf(points))
    routes.push({
      edgeId: edge.id,
      from: edge.from,
      to: edge.to,
      points,
      arrow: { x: dstX, y: dstY, dir: side.dst === 'left' ? 'right' : 'left' },
    })
  }
  return routes
}

function cmp(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0
}

function gridX(roleCount: number): number[] {
  const { PAD, NODE_W, COL_GAP, TRACK } = GRAPH
  const xs: number[] = [PAD - 6]
  for (let c = 0; c < roleCount - 1; c++) {
    const right = PAD + c * (NODE_W + COL_GAP) + NODE_W
    for (const track of TRACK) xs.push(right + track)
  }
  xs.push(PAD + (roleCount - 1) * (NODE_W + COL_GAP) + NODE_W + 6)
  return unique(xs)
}

function gridY(maxPerRole: number, height: number, srcY: number, dstY: number): number[] {
  const { NODE_H, ROW_GAP, LANE, TOP_LANE, BOTTOM_LANE } = GRAPH
  const ys: number[] = [TOP_LANE, height - BOTTOM_LANE]
  for (let i = 0; i < maxPerRole - 1; i++) {
    const bottom = Y0 + i * (NODE_H + ROW_GAP) + NODE_H
    for (const lane of LANE) ys.push(bottom + lane)
  }
  ys.push(srcY, dstY)
  return unique(ys)
}

function unique(values: number[]): number[] {
  return [...new Set(values)].sort((a, b) => a - b)
}

function inside(rect: Rect, x: number, y: number): boolean {
  return x > rect.x1 && x < rect.x2 && y > rect.y1 && y < rect.y2
}

function crossesH(rect: Rect, y: number, xa: number, xb: number): boolean {
  return y > rect.y1 && y < rect.y2 && Math.max(xa, rect.x1) < Math.min(xb, rect.x2)
}

function crossesV(rect: Rect, x: number, ya: number, yb: number): boolean {
  return x > rect.x1 && x < rect.x2 && Math.max(ya, rect.y1) < Math.min(yb, rect.y2)
}

function shareCost(axis: 'h' | 'v', pos: number, a: number, b: number, used: Seg[]): number {
  let overlap = 0
  for (const seg of used) {
    if (seg.axis !== axis || seg.pos !== pos) continue
    const lo = Math.max(a, Math.min(seg.a, seg.b) - GRAPH.CLEARANCE)
    const hi = Math.min(b, Math.max(seg.a, seg.b) + GRAPH.CLEARANCE)
    if (hi > lo) overlap += hi - lo
  }
  return overlap * GRAPH.SHARE_COST
}

type Heap = { f: number; cost: number; xi: number; yi: number; dir: number; prev: Heap | null }

function less(a: Heap, b: Heap): boolean {
  if (a.f !== b.f) return a.f < b.f
  if (a.cost !== b.cost) return a.cost < b.cost
  if (a.xi !== b.xi) return a.xi < b.xi
  if (a.yi !== b.yi) return a.yi < b.yi
  return a.dir < b.dir
}

const DIRS: readonly (readonly [number, number])[] = [
  [1, 0],
  [0, 1],
  [-1, 0],
  [0, -1],
]

/** orthoRoute is an A* over the sparse grid: (xIndex, yIndex, dirIndex). */
function orthoRoute(
  xs: number[],
  ys: number[],
  srcX: number,
  srcY: number,
  dstX: number,
  dstY: number,
  obstacles: Rect[],
  used: Seg[],
): GraphPoint[] {
  const sxi = xs.indexOf(srcX)
  const syi = ys.indexOf(srcY)
  const txi = xs.indexOf(dstX)
  const tyi = ys.indexOf(dstY)
  const free = (xi: number, yi: number) => !obstacles.some((r) => inside(r, xs[xi], ys[yi]))
  const open = (dir: number, xi: number, yi: number, nxi: number, nyi: number): boolean => {
    const xa = xs[xi]
    const ya = ys[yi]
    const xb = xs[nxi]
    const yb = ys[nyi]
    if (dir === 1 || dir === 3) {
      const [lo, hi] = xa < xb ? [xa, xb] : [xb, xa]
      return !obstacles.some((r) => crossesH(r, ya, lo, hi))
    }
    const [lo, hi] = ya < yb ? [ya, yb] : [yb, ya]
    return !obstacles.some((r) => crossesV(r, xa, lo, hi))
  }
  const heuristic = (xi: number, yi: number) => Math.abs(xs[xi] - xs[txi]) + Math.abs(ys[yi] - ys[tyi])

  const best = new Map<number, number>()
  const keyOf = (xi: number, yi: number, dir: number) => ((xi * ys.length + yi) * 5) + dir
  const heap: Heap[] = []
  const push = (node: Heap) => {
    heap.push(node)
    let i = heap.length - 1
    while (i > 0) {
      const parent = (i - 1) >> 1
      if (!less(heap[i], heap[parent])) break
      ;[heap[i], heap[parent]] = [heap[parent], heap[i]]
      i = parent
    }
  }
  const pop = (): Heap | undefined => {
    if (heap.length === 0) return undefined
    const top = heap[0]
    const last = heap.pop() as Heap
    if (heap.length > 0) {
      heap[0] = last
      let i = 0
      for (;;) {
        const left = i * 2 + 1
        const right = left + 1
        let smallest = i
        if (left < heap.length && less(heap[left], heap[smallest])) smallest = left
        if (right < heap.length && less(heap[right], heap[smallest])) smallest = right
        if (smallest === i) break
        ;[heap[i], heap[smallest]] = [heap[smallest], heap[i]]
        i = smallest
      }
    }
    return top
  }

  const start: Heap = { f: heuristic(sxi, syi), cost: 0, xi: sxi, yi: syi, dir: 0, prev: null }
  best.set(keyOf(sxi, syi, 0), 0)
  push(start)

  let goal: Heap | undefined
  while (heap.length > 0) {
    const node = pop() as Heap
    if (node.cost > (best.get(keyOf(node.xi, node.yi, node.dir)) ?? Infinity)) continue
    if (node.xi === txi && node.yi === tyi) {
      goal = node
      break
    }
    for (let d = 1; d <= 4; d++) {
      const nxi = node.xi + DIRS[d - 1][0]
      const nyi = node.yi + DIRS[d - 1][1]
      if (nxi < 0 || nyi < 0 || nxi >= xs.length || nyi >= ys.length) continue
      if (!free(nxi, nyi)) continue
      if (!open(d, node.xi, node.yi, nxi, nyi)) continue
      const xa = xs[node.xi]
      const ya = ys[node.yi]
      const xb = xs[nxi]
      const yb = ys[nyi]
      const length = Math.abs(xb - xa) + Math.abs(yb - ya)
      const turn = node.dir !== 0 && node.dir !== d ? GRAPH.TURN_COST : 0
      const shared = d === 1 || d === 3
        ? shareCost('h', ya, Math.min(xa, xb), Math.max(xa, xb), used)
        : shareCost('v', xa, Math.min(ya, yb), Math.max(ya, yb), used)
      const cost = node.cost + length + turn + shared
      const key = keyOf(nxi, nyi, d)
      if (cost >= (best.get(key) ?? Infinity)) continue
      best.set(key, cost)
      push({ f: cost + heuristic(nxi, nyi), cost, xi: nxi, yi: nyi, dir: d, prev: node })
    }
  }
  if (!goal) throw new Error('buGraphLayout: no route found')

  const points: GraphPoint[] = []
  for (let node: Heap | null = goal; node; node = node.prev) points.push({ x: xs[node.xi], y: ys[node.yi] })
  points.reverse()
  return simplify(points)
}

/** simplify drops the middle point of every straight run. */
function simplify(points: GraphPoint[]): GraphPoint[] {
  const out: GraphPoint[] = []
  for (const point of points) {
    const last = out[out.length - 1]
    if (last && last.x === point.x && last.y === point.y) continue
    const prev = out[out.length - 2]
    if (prev && last) {
      const sameX = prev.x === last.x && last.x === point.x
      const sameY = prev.y === last.y && last.y === point.y
      if (sameX || sameY) {
        out[out.length - 1] = point
        continue
      }
    }
    out.push(point)
  }
  return out
}

function segmentsOf(points: GraphPoint[]): Seg[] {
  const out: Seg[] = []
  for (let i = 1; i < points.length; i++) {
    const a = points[i - 1]
    const b = points[i]
    if (a.y === b.y) out.push({ axis: 'h', pos: a.y, a: Math.min(a.x, b.x), b: Math.max(a.x, b.x) })
    else out.push({ axis: 'v', pos: a.x, a: Math.min(a.y, b.y), b: Math.max(a.y, b.y) })
  }
  return out
}
