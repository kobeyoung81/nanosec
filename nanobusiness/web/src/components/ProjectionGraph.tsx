import { useEffect, useMemo, useRef, useState } from 'react'
import { buildGraph, type GraphTask, type GraphTransition } from '../lib/buGraph'
import { fitScale, layoutGraph, roleClass, type GraphPoint } from '../lib/buGraphLayout'
import { labelOf } from '../lib/buDisplay'
import type { PanelContext } from '../contract'

function truncate(text: string, max: number): string {
  return text.length > max ? `${text.slice(0, max)}…` : text
}

function polyline(points: GraphPoint[]): string {
  return points.map((point, index) => `${index === 0 ? 'M' : 'L'}${point.x},${point.y}`).join(' ')
}

/**
 * The read-only projection of a published definition. It is a picture of the
 * transitions, not an editor: dragging a node would create a second source of
 * truth beside the spec.
 *
 * The layout is a swimlane by column — one column per role, tasks stacked
 * top-down inside it in execution order — and the edges are orthogonal routes
 * that keep clear of the boxes (see `lib/buGraphLayout.ts`). The workflow name
 * sits in the title bar, so the blocks only carry the task itself.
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
  const layout = useMemo(() => (graph.nodes.length ? layoutGraph(graph) : null), [graph])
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

  if (tasks.length === 0 || !layout) {
    return <EmptyState title={ctx.t('bu.console.graphEmpty')} description={ctx.t('bu.console.graphEmptyHint')} />
  }

  const { columns, boxes, routes, width, height } = layout
  const scale = zoom * fitScale(boxW, width)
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
            <marker
              id="bu-arrow"
              viewBox="-1 -1 10 10"
              markerWidth="10"
              markerHeight="10"
              refX="9"
              refY="5"
              orient="auto"
              markerUnits="userSpaceOnUse"
            >
              <path d="M1,1 L9,5 L1,9 z" className="bu-arrow-tip" />
            </marker>
          </defs>
          {columns.map((column) => (
            <text
              key={column.role}
              data-graph-role={column.role}
              className={`bu-role-label ${roleClass(column.index)}`}
              textAnchor="middle"
              x={column.headerX}
              y={column.headerY}
            >
              {truncate(column.role, 7)}
            </text>
          ))}
          {routes.map((route) => (
            <path
              key={route.edgeId}
              data-graph-edge={route.edgeId}
              className="bu-edge"
              d={polyline(route.points)}
              markerEnd="url(#bu-arrow)"
            />
          ))}
          {boxes.map((box) => {
            const isPicked = picked === box.key
            return (
              <g key={box.key} data-graph-node={box.key} onClick={() => setPicked(box.key)} className="cursor-pointer">
                <rect
                  className={`bu-node ${roleClass(box.roleIndex)}${isPicked ? ' bu-node-picked' : ''}`}
                  x={box.x}
                  y={box.y}
                  width={box.w}
                  height={box.h}
                  rx="7"
                />
                <text className="bu-node-name" x={box.x + 8} y={box.y + 13}>{truncate(box.label, 10)}</text>
                <text className="bu-node-key" x={box.x + 8} y={box.y + 25}>{box.key}</text>
              </g>
            )
          })}
        </svg>
      </div>
      {pickedTask && (
        <div data-graph-picked={pickedTask.key} className="flex items-center gap-2 text-xs">
          <span className="text-sm font-medium">{labelOf(pickedTask.title, pickedTask.key)}</span>
          <span className="font-mono text-xs text-muted-foreground">{pickedTask.key}</span>
          <Badge variant="secondary">{pickedTask.role || '—'}</Badge>
        </div>
      )}
    </div>
  )
}
