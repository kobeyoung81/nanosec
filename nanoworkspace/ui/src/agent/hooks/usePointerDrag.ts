// Pointer-driven drag for the agent sidebar, following the artifact library's
// long-press pattern (see nanoartifacts/web/src/app.tsx: beginPress): holding for
// HOLD_MS turns a press into a drag, wander past HOLD_SLOP_PX and the gesture
// stays an ordinary click or scroll. No drag library and no HTML5 drag-and-drop —
// the latter is cancellable by any page/extension listener.
//
// The listeners are attached per gesture (on window), so the pointer may leave
// the row: the promise is a little state machine — press → drag → commit/cancel.

import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { CLICK_SUPPRESS_MS, HOLD_MS, holdCancelled } from '../lib/agentDrag'

export type PointerDrag = {
  /** Caller-defined kind ("agent" or "group"). */
  kind: string
  /** The dragged item's id. */
  id: string
  /** Pointer position, in viewport coordinates (the ghost is drawn here). */
  x: number
  y: number
  /** Element the pointer is over, or null when it is not over a drop target. */
  overID: string | null
  /** For agent drags: the row the pointer is over, if any. */
  overAgentID: string | null
  /** For ordered drags: which side of the target the item would land on. */
  placement: 'before' | 'after' | null
}

export type DropResolution = {
  overID: string
  overAgentID?: string | null
  placement?: 'before' | 'after'
} | null

export function usePointerDrag({
  enabled,
  resolve,
  onCommit,
}: {
  enabled: boolean
  /** Reads the element under the pointer and turns it into a drop target. */
  resolve: (x: number, y: number, kind: string, draggedID: string) => DropResolution
  /** Called once on pointerup when the pointer was over a target. */
  onCommit: (drag: PointerDrag) => void
}) {
  const dragRef = useRef<PointerDrag | null>(null)
  const [drag, setDrag] = useState<PointerDrag | null>(null)
  // Latest-ref: the listeners are bound once per gesture, but they must see the
  // current resolver and commit callback without re-binding.
  const resolveRef = useRef(resolve)
  const commitRef = useRef(onCommit)
  useEffect(() => {
    resolveRef.current = resolve
    commitRef.current = onCommit
  })
  // The gesture that currently owns the window listeners; every exit path
  // (commit, cancel, a new press, unmount) tears down the same set.
  const teardownRef = useRef<() => void>(() => {})
  useEffect(() => () => teardownRef.current(), [])

  const pressStart = useCallback(
    (kind: string, id: string, event: ReactPointerEvent) => {
      if (!enabled || event.button !== 0) {
        return
      }
      // A second press replaces whatever gesture was still pending.
      teardownRef.current()
      const startX = event.clientX
      const startY = event.clientY

      const onTouchMove = (move: TouchEvent) => move.preventDefault()
      const onContextMenu = (menu: Event) => menu.preventDefault()

      // After a drag the browser sends one click (pointerup's default). It must
      // not select or toggle anything: swallow that one click, briefly.
      const swallowClick = () => {
        const cleanup = () => {
          window.clearTimeout(timer)
          window.removeEventListener('click', onClick, true)
        }
        const onClick = (click: MouseEvent) => {
          click.stopPropagation()
          click.preventDefault()
          cleanup()
        }
        const timer = window.setTimeout(cleanup, CLICK_SUPPRESS_MS)
        window.addEventListener('click', onClick, true)
      }

      const releaseBody = () => {
        document.body.style.userSelect = ''
        document.body.style.cursor = ''
        window.removeEventListener('touchmove', onTouchMove)
        window.removeEventListener('contextmenu', onContextMenu)
      }

      const detach = () => {
        window.clearTimeout(timer)
        window.removeEventListener('pointermove', onMove)
        window.removeEventListener('pointerup', onUp)
        window.removeEventListener('pointercancel', onCancel)
        window.removeEventListener('keydown', onKey)
        teardownRef.current = () => {}
      }

      const finish = (commit: boolean) => {
        const current = dragRef.current
        dragRef.current = null
        setDrag(null)
        detach()
        // Only a real drag released the body and swallows the click: cancelling
        // the hold (or a short tap) leaves the press an ordinary click.
        if (current) {
          releaseBody()
          swallowClick()
        }
        if (commit && current && current.overID !== null) {
          commitRef.current(current)
        }
      }

      const onMove = (move: PointerEvent) => {
        const active = dragRef.current
        if (!active) {
          // Still a press: a little movement means scrolling or clicking, not
          // holding; give the gesture back without entering a drag.
          if (holdCancelled(startX, startY, move.clientX, move.clientY)) {
            detach()
          }
          return
        }
        const resolved = resolveRef.current(move.clientX, move.clientY, active.kind, active.id)
        const next: PointerDrag = {
          ...active,
          x: move.clientX,
          y: move.clientY,
          overID: resolved?.overID ?? null,
          overAgentID: resolved?.overAgentID ?? null,
          placement: resolved?.placement ?? null,
        }
        dragRef.current = next
        setDrag(next)
      }
      const onUp = () => finish(true)
      const onCancel = () => finish(false)
      const onKey = (event: KeyboardEvent) => {
        if (event.key === 'Escape') {
          finish(false)
        }
      }

      const timer = window.setTimeout(() => {
        const initial: PointerDrag = {
          kind,
          id,
          x: startX,
          y: startY,
          overID: null,
          overAgentID: null,
          placement: null,
        }
        dragRef.current = initial
        setDrag(initial)
        // The gesture is a drag now: no text selection, a grabbing cursor, and
        // the touch scroll / long-press menu stopped while the finger is down.
        document.body.style.userSelect = 'none'
        document.body.style.cursor = 'grabbing'
        window.addEventListener('touchmove', onTouchMove, { passive: false })
        window.addEventListener('contextmenu', onContextMenu)
      }, HOLD_MS)

      window.addEventListener('pointermove', onMove)
      window.addEventListener('pointerup', onUp)
      window.addEventListener('pointercancel', onCancel)
      window.addEventListener('keydown', onKey)
      teardownRef.current = () => {
        releaseBody()
        detach()
      }
    },
    [enabled],
  )

  return { drag, pressStart }
}
