// The composer's geometry, in one place.
//
// Both surfaces draw the same box: one border, a field that grows and scrolls, and
// a toolbar band the field's `mb-12` reserves. Before this, each side wrote its own
// class strings, and the two drifted — different field heights, different focus
// rings, one with a toolbar layer and one without. Matching values are the thing
// the acceptance check pins, so they must come from one definition rather than from
// two places that happen to agree today.

/** The growing field inside the box. */
export const COMPOSER_FIELD_CLASS =
  'mb-12 min-h-[48px] max-h-[152px] w-full resize-none rounded-none border-0 bg-transparent px-3 py-2 shadow-none focus-visible:ring-0'

/** The bordered box that holds the field; the toolbar overlays its bottom band. */
export const COMPOSER_BOX_CLASS =
  'relative z-10 w-full rounded-md border border-input bg-transparent shadow-sm focus-within:ring-2 focus-within:ring-ring'

/** The toolbar band: 44px, sitting on the box's bottom edge. */
export const COMPOSER_TOOLBAR_CLASS =
  'absolute inset-x-px bottom-px z-20 flex h-11 items-center rounded-b-[7px] bg-card'
