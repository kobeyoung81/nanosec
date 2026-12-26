// The pure rules behind the user-scoped browsers (file and git): where a path
// lives in the data root, when the selected agent is settled enough to resolve
// from, and which entries of the user home the server keeps protected. They
// import no DOM so they can be unit-tested.

export type BrowseResolutionKind = 'initial' | 'switch' | 'none'

/** parentPath returns the containing directory of a data-root relative path. */
export function parentPath(path: string): string | null {
  if (path === '') {
    return null
  }
  const parts = path.split('/').filter(Boolean)
  parts.pop()
  return parts.join('/')
}

/**
 * selectionGate decides whether the selected agent is settled enough to resolve
 * a browsing path from. The agent list can arrive (from a cache) before the
 * selection is made: a list with no selection while nothing is loading or
 * failing is that window, and resolving in it would pin the wrong default.
 */
export function selectionGate(
  selectedAgent: string | null,
  agentCount: number,
  loading: boolean,
  agentsError: boolean,
): 'ready' | 'wait' {
  if (selectedAgent !== null) {
    return 'ready'
  }
  if (loading) {
    return 'wait'
  }
  if (agentCount === 0 || agentsError) {
    return 'ready'
  }
  return 'wait'
}

/**
 * browseResolutionKind chooses what to do for the current selection: the first
 * resolution, a switch to another agent's home, or nothing. A selection that
 * appears after a confirmed empty state (lastAgent null → "b") is a switch.
 */
export function browseResolutionKind(
  resolved: boolean,
  lastAgent: string | null,
  selectedAgent: string | null,
): BrowseResolutionKind {
  if (!resolved) {
    return 'initial'
  }
  if (selectedAgent === null) {
    return 'none'
  }
  if (lastAgent !== selectedAgent) {
    return 'switch'
  }
  return 'none'
}

export type ResolveUserBrowsePathArgs = {
  kind: 'initial' | 'switch' | 'recover'
  remembered?: string | null
  current?: string
  defaultPath?: string | null
  readable: (path: string) => Promise<boolean>
}

/**
 * resolveUserBrowsePath returns the path to open, or null to leave the current
 * one alone. `initial` prefers the remembered directory but only keeps it when
 * it is readable; `switch` always goes to the agent's home; `recover` moves
 * away only to a reachable agent home, so a failing container keeps the user's
 * place instead of silently moving it.
 */
export async function resolveUserBrowsePath(args: ResolveUserBrowsePathArgs): Promise<string | null> {
  if (args.kind === 'initial') {
    const remembered = args.remembered ?? null
    if (remembered === null) {
      return args.defaultPath ?? ''
    }
    if (await args.readable(remembered)) {
      return remembered
    }
    if (args.defaultPath !== null && args.defaultPath !== undefined && (await args.readable(args.defaultPath))) {
      return args.defaultPath
    }
    return remembered
  }
  if (args.kind === 'switch') {
    return args.defaultPath ?? null
  }
  const fallback = args.defaultPath ?? null
  if (fallback !== null && fallback !== '' && fallback !== args.current && (await args.readable(fallback))) {
    return fallback
  }
  return null
}

const PROTECTED_AGENT_NAMES = new Set(['sharedspace', 'agent', 'sessions', 'cron.json', 'media'])

/**
 * isProtectedEntry reports whether an entry in `dir` is a structural entry that
 * must not be deleted, renamed or copied. The agent scope keeps the per-agent
 * name set; the user scope walks the data root by path, matching the server's
 * IsProtectedUser: the root's agents/sharedspace, everything directly under
 * agents (agent homes and user-created folders alike), the agent home registry
 * and the agent-managed runtime roots.
 */
export function isProtectedEntry(
  scope: 'agent' | 'user',
  dir: string,
  entry: { name: string; is_dir: boolean },
): boolean {
  if (scope === 'agent') {
    return PROTECTED_AGENT_NAMES.has(entry.name)
  }
  if (dir === '') {
    return entry.name === 'agents' || entry.name === 'sharedspace'
  }
  if (dir === 'agents') {
    return entry.is_dir || entry.name === '.homes.json'
  }
  if (/^agents\/[^/]+$/.test(dir)) {
    return entry.name === 'agent' || entry.name === 'sharedspace'
  }
  if (/^agents\/[^/]+\/agent$/.test(dir)) {
    return entry.name === 'sessions' || entry.name === 'media' || entry.name === 'cron.json'
  }
  return false
}
