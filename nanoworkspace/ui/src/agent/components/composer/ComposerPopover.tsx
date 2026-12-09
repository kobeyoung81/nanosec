// A composer popover that lives outside the composer's layout.
//
// The composer sits inside a scrolling <form>; a panel positioned with
// `absolute bottom-full` is clipped by that form's `overflow-y-auto` (the CPU
// menu lost its top 56px this way). Rendering into <body> with position: fixed
// removes the panel from every ancestor's clipping and stacking context, which
// is the only fix that does not depend on how the composer is laid out.

import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'

import { anchorFor, type PopoverAlign } from '../../lib/composerPopoverAnchor'
import { cn } from '../../lib/utils'

type Props = {
  open: boolean
  onClose: () => void
  /** The trigger button: the panel opens above it and clicks inside it toggle. */
  anchorRef: RefObject<HTMLElement | null>
  align?: PopoverAlign
  className?: string
  children: ReactNode
}

export function ComposerPopover({ open, onClose, anchorRef, align = 'right', className, children }: Props) {
  const panelRef = useRef<HTMLDivElement | null>(null)
  const [pos, setPos] = useState<{ left: number; bottom: number } | null>(null)

  // Measure before paint: the panel's width decides where it can sit, and a
  // frame at the wrong place is a visible jump.
  useLayoutEffect(() => {
    if (!open) {
      setPos(null)
      return
    }
    const measure = () => {
      const anchor = anchorRef.current
      const panel = panelRef.current
      if (!anchor || !panel) {
        return
      }
      setPos(anchorFor(anchor.getBoundingClientRect(), panel.offsetWidth, {
        width: window.innerWidth,
        height: window.innerHeight,
      }, align))
    }
    measure()
    // Fonts and a late Tabs render can change the width after the first paint.
    const raf = requestAnimationFrame(measure)
    return () => cancelAnimationFrame(raf)
  }, [open, align, anchorRef])

  useEffect(() => {
    if (!open) {
      return
    }
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node
      if (anchorRef.current?.contains(target) || panelRef.current?.contains(target)) {
        return
      }
      // Radix Select/Dropdown content portals to <body>; a click there must not
      // dismiss this popover (the nested menus live outside the panel).
      if ((target as Element)?.closest?.('[data-radix-popper-content-wrapper],[data-radix-select-content],[data-radix-menu-content]')) {
        return
      }
      onClose()
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        onClose()
      }
    }
    // Scrolling anything outside the panel closes it: the anchor's position is
    // now stale, and re-measuring on every scroll event is worse than closing.
    const onScroll = (event: Event) => {
      // A window/document scroll reports a non-Node target; `contains` would
      // throw and the panel would stay open.
      const target = event.target
      if (target instanceof Node && panelRef.current?.contains(target)) {
        return
      }
      onClose()
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onScroll)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onScroll)
    }
  }, [open, onClose, anchorRef])

  if (!open) {
    return null
  }
  return createPortal(
    <div
      ref={panelRef}
      data-composer-popover=""
      className={cn('fixed z-50 overflow-hidden rounded-lg border bg-card shadow-xl', className)}
      style={pos ? { left: pos.left, bottom: pos.bottom } : { left: 0, bottom: 0, visibility: 'hidden' }}
    >
      {children}
    </div>,
    document.body,
  )
}
