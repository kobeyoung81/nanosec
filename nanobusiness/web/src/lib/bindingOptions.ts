// Who may fill a role seat.
//
// A human role only takes people (today: the current account — there is no
// member directory yet). An agent role takes the account's agents, and also the
// current person as the operator: `CheckBindingKind` allows a person in an agent
// seat and refuses an agent in a human seat.

export type AgentOption = { id: string; name: string }
export type BindingChoice = { value: string; label: string; agent: boolean }

export function bindingOptions(kind: string, agents: AgentOption[], userId: string): BindingChoice[] {
  const choices: BindingChoice[] = [
    { value: '', label: '', agent: false },
    { value: `u:${userId}`, label: '', agent: false },
  ]
  if (kind !== 'agent') return choices
  const seen = new Set(choices.map((c) => c.value))
  const out = [...choices]
  const raw = (agents ?? []).map((a) => ({ id: a.id, label: (a.name || a.id).trim() }))
  const counts = new Map<string, number>()
  for (const a of raw) counts.set(a.label, (counts.get(a.label) ?? 0) + 1)
  const roster = raw
    .map((a) => ({
      value: `agent:${a.id}`,
      // Two agents can share a display name; the short id keeps the choices
      // distinguishable without hiding the name.
      label: (counts.get(a.label) ?? 0) > 1 ? `${a.label} · ${a.id.slice(-6)}` : a.label,
      agent: true,
    }))
    .filter((c) => Boolean(c.label))
    .sort((a, b) => a.label.localeCompare(b.label))
  for (const choice of roster) {
    if (seen.has(choice.value)) continue
    seen.add(choice.value)
    out.push(choice)
  }
  return out
}
