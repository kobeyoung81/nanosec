// The scheduled-task list groups by target agent: the account's tasks are
// spread across a handful of agents, and a flat list hides which agent each
// task fires. Only agents that own a task become groups; an empty agent_id is
// its own group with an empty label, which the component names "unknown agent".

import { agentLabel, type ApiAgentRef, type CronTask } from './cronApi'

export type CronGroup = { agentId: string; label: string; tasks: CronTask[] }

export function groupCronTasks(tasks: CronTask[], agents: ApiAgentRef[]): CronGroup[] {
  const groups = new Map<string, CronGroup>()
  for (const task of tasks) {
    const agentId = task.agent_id ?? ''
    let group = groups.get(agentId)
    if (!group) {
      const agent = agents.find((a) => a.id === agentId)
      group = { agentId, label: agentId ? agentLabel(agent, agentId) : '', tasks: [] }
      groups.set(agentId, group)
    }
    group.tasks.push(task)
  }
  return [...groups.values()].sort((a, b) => a.label.localeCompare(b.label))
}
