// The rules behind the git browser's root directory: which favourites an agent
// starts with. They live apart from the components — and import nothing that
// needs a DOM — so they can be unit-tested.

/**
 * Whether the agent's home still needs to be starred by default. It is added
 * once: `alreadyHandled` (the local marker) is what makes a deliberate unstar
 * stick, and a home that is already a favourite never needs adding again.
 */
export function shouldAutoStarAgentHome(args: {
  home: string
  shortcuts: { path: string }[]
  alreadyHandled: boolean
}): boolean {
  if (args.home === '' || args.alreadyHandled) {
    return false
  }
  return !args.shortcuts.some((shortcut) => shortcut.path === args.home)
}

/** The paths of one agent's favourites, which is what the tree shows starred. */
export function starredPaths(agentId: string, shortcuts: { agent_id: string; path: string }[]): Set<string> {
  return new Set(
    shortcuts.filter((shortcut) => shortcut.agent_id === agentId).map((shortcut) => shortcut.path),
  )
}

/** The label a favourite for home is stored under: the folder name, the same
 *  label the manual starring of a directory writes. */
export function agentHomeLabel(home: string): string {
  return home.split('/').filter(Boolean).pop() ?? home
}
