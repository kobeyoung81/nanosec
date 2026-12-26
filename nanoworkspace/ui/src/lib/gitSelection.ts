// The git panel's selection inputs.
//
// The workbench passes the selected agent, the pinned container access id and
// the selection gate as props (the same shape the file panel takes), so another
// panel re-installing a host snapshot on its own render cannot move the git
// browser back to the previous agent. The portal's panel mount passes nothing
// and keeps reading the host, where the shell writes the focused agent.
//
// Pure, so the precedence and the stale-host case are unit-tested without a DOM.

export type GitSelectionInput = {
  /** Selected agent from the workbench; undefined means "read the host". */
  propSelectedAgent?: string | null
  /** Pinned container access id from the workbench. */
  propContainerAgentId?: string
  /** Selection gate result from the workbench. */
  propSelectionReady?: boolean
  /** The host's focused agent (portal mount). */
  hostAgentId?: string
  hostContainerAgentId?: string
  hostSelectionReady?: boolean
}

export type GitSelection = {
  /** Selected agent (drives the path and the git facts). */
  selected: string | null
  /** Container access id (drives the data calls). */
  access: string | null
  /** Whether the selection is settled enough to resolve a path. */
  ready: boolean
}

export function resolveGitSelection(input: GitSelectionInput): GitSelection {
  const selected =
    input.propSelectedAgent !== undefined ? input.propSelectedAgent : (input.hostAgentId ?? null)
  const access = input.propContainerAgentId ?? input.hostContainerAgentId ?? selected
  const ready =
    (input.propSelectionReady !== undefined ? input.propSelectionReady : input.hostSelectionReady) !== false
  return { selected, access, ready }
}
