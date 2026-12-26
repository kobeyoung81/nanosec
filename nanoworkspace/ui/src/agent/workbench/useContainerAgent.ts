// The container access agent id: an agent id that resolves the user's
// container tunnel (owner lookup and routing are per agent, the tunnel is per
// user). File, git and terminal requests carry one so switching the selected
// agent never changes the URL they are addressed to.
//
// The id is pinned once — the first non-null value — and only replaced when the
// pinned agent disappears from the list. Pin via state, not a ref written during
// render: the pinned value is read by effects and must be stable across renders.

import { useEffect, useState } from 'react'
import { useWorkbench } from './context'

export function pickContainerAgent(
  pinned: string | null,
  agents: { id: string }[],
  selectedAgent: string | null,
): string | null {
  if (pinned !== null && agents.some((agent) => agent.id === pinned)) {
    return pinned
  }
  return selectedAgent ?? agents[0]?.id ?? null
}

export function useContainerAgent(): string | null {
  const { selectedAgent, agents } = useWorkbench()
  const [pinned, setPinned] = useState<string | null>(null)
  const current = pickContainerAgent(pinned, agents, selectedAgent)
  useEffect(() => {
    if (current !== null && current !== pinned) {
      setPinned(current)
    }
  }, [current, pinned])
  return current
}
