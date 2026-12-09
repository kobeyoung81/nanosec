// The phone's bottom bar and its tab set, as two rules that are easy to confuse.
//
// The bar is the *picker*: it lists every panel the console ships, always. The tab
// set is what is *open*: one panel shows at a time, and closing one removes it from
// the set. Keeping them apart is the whole point — a bar that lists only the open
// set has no way to open anything else, and closing the active panel makes its own
// icon disappear (both regressions from 20995ba).

/**
 * The panels the bar shows. Every panel, on every viewport: a panel missing here
 * cannot be opened at all.
 */
export function barPanels<T extends { id: string }>(descriptors: T[]): T[] {
  return descriptors
}

export type MobileSelection = { tabs: string[]; active: string | null }

/**
 * What a tap on the bar means on a phone:
 *   - not open      → open it and show it;
 *   - open, active  → close it (the tab set loses it; the bar keeps the icon);
 *   - open, idle    → show it.
 */
export function toggleMobilePanel(tabs: string[], active: string | null, panelID: string): MobileSelection {
  if (!tabs.includes(panelID)) {
    return { tabs: [...tabs, panelID], active: panelID }
  }
  if (active === panelID) {
    return { tabs: tabs.filter((id) => id !== panelID), active: null }
  }
  return { tabs, active: panelID }
}
