// Where a composer popover sits, given its trigger and the viewport.
//
// The panel is rendered into <body> with position: fixed, so this is the whole
// geometry: it opens upward from the trigger (the composer lives at the bottom
// of the pane), and its horizontal edge is clamped so a wide panel on a narrow
// phone cannot run off screen.
//
// Kept as a pure function because jsdom does no layout: the numbers are what a
// test can check.

export type PopoverAlign = 'left' | 'right'

export type AnchorRect = {
  top: number
  left: number
  right: number
  bottom: number
}

export type PopoverViewport = {
  width: number
  height: number
}

export type PopoverPosition = {
  left: number
  bottom: number
}

/** Gap between the trigger and the panel's bottom edge (matches `mb-1`). */
const GAP = 4
/** Minimum distance from either viewport edge. */
const MARGIN = 8

/**
 * anchorFor opens the panel above the trigger.
 *
 * `align` decides which trigger edge the panel lines up with; the result is
 * clamped into the viewport, so a 22rem panel under a button near the right
 * edge (390px wide phone) stays fully visible.
 */
export function anchorFor(
  anchor: AnchorRect,
  panelWidth: number,
  viewport: PopoverViewport,
  align: PopoverAlign,
): PopoverPosition {
  const preferred = align === 'right' ? anchor.right - panelWidth : anchor.left
  const maxLeft = Math.max(MARGIN, viewport.width - panelWidth - MARGIN)
  const left = Math.min(Math.max(preferred, MARGIN), maxLeft)
  return { left, bottom: viewport.height - anchor.top + GAP }
}
