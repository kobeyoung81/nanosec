import { useRef } from 'react'

import { DEFAULT_SPLIT, MIN_SPLIT, maxSplit, splitFromDrag, splitFromKey } from '../lib/panelLayout'

type SplitHandleProps = {
  width: number
  containerWidth: number
  onChange: (next: number) => void
  label: string
  hint?: string
}

/**
 * The drag handle between the instance list and the task column.
 *
 * Pointer, keyboard and double-click all end in `onChange`; the width maths stays
 * in `panelLayout.ts`. The drag origin is frozen on pointerdown, so a container
 * that resizes mid-drag cannot make the width jump.
 */
export function SplitHandle({ width, containerWidth, onChange, label, hint }: SplitHandleProps) {
  const drag = useRef<{ id: number; startX: number; startWidth: number } | null>(null)

  return (
    <div
      data-split-handle=""
      role="separator"
      aria-orientation="vertical"
      aria-valuenow={Math.round(width)}
      aria-valuemin={MIN_SPLIT}
      aria-valuemax={Math.max(maxSplit(containerWidth), Math.round(width))}
      aria-label={label}
      title={hint}
      tabIndex={0}
      style={{ left: 'var(--bu-split)' }}
      className="absolute inset-y-0 z-10 hidden w-2 -translate-x-1/2 cursor-col-resize touch-none outline-none focus-visible:ring-2 focus-visible:ring-ring md:flex"
      onPointerDown={(e) => {
        e.preventDefault()
        e.currentTarget.setPointerCapture(e.pointerId)
        drag.current = { id: e.pointerId, startX: e.clientX, startWidth: width }
      }}
      onPointerMove={(e) => {
        if (!drag.current || drag.current.id !== e.pointerId) return
        onChange(splitFromDrag(drag.current.startWidth, drag.current.startX, e.clientX, containerWidth))
      }}
      onPointerUp={() => { drag.current = null }}
      onPointerCancel={() => { drag.current = null }}
      onLostPointerCapture={() => { drag.current = null }}
      onKeyDown={(e) => {
        const next = splitFromKey(width, e.key, containerWidth)
        if (next === width) return
        e.preventDefault()
        onChange(next)
      }}
      onDoubleClick={() => onChange(DEFAULT_SPLIT)}
    >
      <span className="mx-auto h-full w-px bg-border" />
    </div>
  )
}
