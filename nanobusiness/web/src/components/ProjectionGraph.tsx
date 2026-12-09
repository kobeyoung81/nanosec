import { useEffect, useMemo, useRef, useState } from 'react'
import { buildGraph, type GraphTask, type GraphTransition } from '../lib/buGraph'
import type { PanelContext } from '../contract'

const NODE_W = 132
const NODE_H = 30
const COL_GAP = 40
const ROW_GAP = 18
const LABEL_W = 96
const PAD = 16

/**
 * The read-only projection of a published definition. It is a picture of the
 * transitions, not an editor: dragging a node would create a second source of
 * truth beside the spec.
 *
 * The layout is a swimlane — one row per role, tasks left to right in execution
 * order. The workflow name sits in the title bar, so the blocks only carry the
 * task itself.
 */
export function ProjectionGraph({
  ctx, tasks, transitions, workflow, workflowName,
}: {
  ctx: PanelContext
  tasks: GraphTask[]
  transitions: GraphTransition[]
  workflow: string
  workflowName?: string
}) {
  const ui = ctx.ui as Record<string, any>
  const { Badge, EmptyState } = ui
  const graph = useMemo(() => buildGraph(tasks, transitions), [tasks, transitions])
  const [zoom, setZoom] = useState(1)
  const [picked, setPicked] = useState<string>('')
  const [boxW, setBoxW] = useState(0)
  const wrapRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    const ro = new ResizeObserver(() => setBoxW(el.clientWidth))
    ro.observe(el)
    setBoxW(el.clientWidth)
    return () => ro.disconnect()
  }, [])

  if (tasks.length === 0) {
    return <EmptyState title={ctx.t('bu.console.graphEmpty')} description={ctx.t('bu.console.graphEmptyHint')} />
  }

  const x = (index: number) => LABEL_W + index * (NODE_W + COL_GAP)
  const y = (roleIndex: number) => PAD + roleIndex * (NODE_H + ROW_GAP)
  const width = LABEL_W + graph.maxPerRole * (NODE_W + COL_GAP) - COL_GAP + PAD
  const height = PAD + graph.roles.length * (NODE_H + ROW_GAP)
  const pos = new Map<string, { x: number; y: number }>()
  for (const role of graph.roles) {
    const roleIndex = graph.roles.indexOf(role)
    for (const node of graph.nodes) {
      if (node.role === role) pos.set(node.key, { x: x(node.index), y: y(roleIndex) })
    }
  }
  const fit = boxW > 0 ? Math.min(1, (boxW - 2) / width) : 1
  const scale = zoom * fit
  const pickedTask = tasks.find((t) => t.key === picked)

  return (
    <div data-bu-graph="" data-workflow={workflow} className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <span data-graph-title="" className="text-sm font-medium">{workflowName || workflow}</span>
        <span className="text-muted-foreground">{ctx.t('bu.console.graphHint', { nodes: graph.nodes.length, edges: graph.edges.length })}</span>
        <div className="ml-auto flex gap-1">
          <button type="button" data-graph-zoom="out" className="rounded border px-2" onClick={() => setZoom((z) => Math.max(0.5, z - 0.1))}>−</button>
          <button type="button" data-graph-zoom="reset" className="rounded border px-2" onClick={() => setZoom(1)}>{ctx.t('bu.console.graphReset')}</button>
          <button type="button" data-graph-zoom="in" className="rounded border px-2" onClick={() => setZoom((z) => Math.min(2, z + 0.1))}>＋</button>
        </div>
      </div>
      <div ref={wrapRef} className="overflow-auto rounded-md border bg-background p-2">
        <svg
          width={width * scale}
          height={height * scale}
          viewBox={`0 0 ${width} ${height}`}
          role="img"
          aria-label={ctx.t('bu.console.design.projection')}
        >
          <defs>
            <marker id="bu-arrow" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
              <path d="M0,0 L8,4 L0,8 z" fill="currentColor" />
            </marker>
          </defs>
          {graph.roles.map((role, index) => (
            <g key={role}>
              {index > 0 && (
                <line
                  x1="0"
                  y1={y(index) - ROW_GAP / 2}
                  x2={width}
                  y2={y(index) - ROW_GAP / 2}
                  stroke="currentColor"
                  strokeWidth="1"
                  opacity="0.08"
                />
              )}
              <text data-graph-role={role} x={8} y={y(index) + 19} fontSize="11" fontWeight="600" fill="currentColor">
                {role.length > 7 ? `${role.slice(0, 7)}…` : role}
              </text>
            </g>
          ))}
          {graph.edges.map((edge) => {
            const from = pos.get(edge.from)
            const to = pos.get(edge.to)
            if (!from || !to) return null
            const x1 = from.x + NODE_W
            const y1 = from.y + NODE_H / 2
            const x2 = to.x
            const y2 = to.y + NODE_H / 2
            const mid = (x1 + x2) / 2
            return (
              <path
                key={edge.id}
                d={`M${x1},${y1} C${mid},${y1} ${mid},${y2} ${x2},${y2}`}
                fill="none"
                stroke="currentColor"
                strokeWidth="1"
                markerEnd="url(#bu-arrow)"
                opacity="0.45"
              />
            )
          })}
          {graph.nodes.map((node) => {
            const p = pos.get(node.key)
            if (!p) return null
            const label = node.label.length > 12 ? `${node.label.slice(0, 12)}…` : node.label
            return (
              <g
                key={node.key}
                data-graph-node={node.key}
                transform={`translate(${p.x},${p.y})`}
                onClick={() => setPicked(node.key)}
                className="cursor-pointer"
              >
                <rect
                  width={NODE_W}
                  height={NODE_H}
                  rx="7"
                  fill={picked === node.key ? 'var(--primary-weak, #edf2ff)' : 'var(--card, #fff)'}
                  stroke={picked === node.key ? 'var(--primary, #165dfc)' : 'var(--border, #e2e6eb)'}
                  strokeWidth={picked === node.key ? 2 : 1}
                />
                <text x="8" y="19" fontSize="11" fill="currentColor">
                  <tspan fontWeight="600">{node.key}</tspan>
                  <tspan dx="6">{label}</tspan>
                </text>
              </g>
            )
          })}
        </svg>
      </div>
      {pickedTask && (
        <div data-graph-picked={pickedTask.key} className="flex items-center gap-2 text-xs">
          <span className="font-mono">{pickedTask.key}</span>
          <span>{pickedTask.title}</span>
          <Badge variant="secondary">{pickedTask.role || '—'}</Badge>
        </div>
      )}
    </div>
  )
}
