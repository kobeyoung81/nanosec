// The mobile workbench's default panel set.
//
// On a phone the workbench shows one panel at a time, so the set of open panels
// is the only navigation there is. The first four are product §5's (agents,
// conversation, files, tasks); the business task panel follows them, because
// execution is the only business surface a phone has (the console does not
// render below 768). The strip scrolls horizontally instead of dropping panels.
//
// The group chat is a panel of its own (another icon, its own tab), so the set
// carries both and the phone can switch between a conversation and a group
// without one replacing the other. Its roster is a drawer under the header, not
// a tab.

/** The plugins a phone opens with, in tab order. */
export const MOBILE_DEFAULT_TABS = ['agents', 'chat', 'channel', 'files', 'tasks', 'business.tasks'] as const

/** Which of them the phone shows first. */
export const MOBILE_DEFAULT_ACTIVE = 'chat'

/**
 * The mobile tab set for a build shipping `pluginIds`, in tab order.
 *
 * A manifest that declares none of the defaults falls back to its first plugin,
 * so the phone is never left with no way to switch panels.
 */
export function defaultMobileTabs(pluginIds: string[]): string[] {
  const known = new Set(pluginIds)
  const tabs = MOBILE_DEFAULT_TABS.filter((id) => known.has(id))
  return tabs.length > 0 ? tabs : pluginIds.slice(0, 1)
}

/** Which of `tabs` the phone shows first. */
export function defaultMobileActive(tabs: string[]): string | null {
  return tabs.includes(MOBILE_DEFAULT_ACTIVE) ? MOBILE_DEFAULT_ACTIVE : (tabs[0] ?? null)
}
