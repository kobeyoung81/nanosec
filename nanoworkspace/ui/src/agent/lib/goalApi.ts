// The long-running goal API, over this module's own endpoints.
//
// The draft is a server object (design §13), so the card never holds the truth:
// every edit is a call, and the six-check verdict that decides whether "开始" is
// enabled comes back with each answer.

import { getHost } from '../../host'

export type GoalVerdict = {
  filled: string[]
  missing: string[]
  blockers: string[]
  risks: string[]
}

export type GoalEvidence = {
  kind: string
  cmd?: string
  exit?: number
  tail?: string
  path?: string
  note?: string
  items?: { text: string; done: boolean }[]
}

export type Goal = {
  id: string
  user_id: string
  agent_id: string
  session_key: string
  chat_id?: string
  origin?: string
  /** A name, never the "how". Display code reads `condition` instead. */
  title?: string
  /** The draft's "怎么走" answer; it used to be stored in `title`. */
  approach?: string
  condition?: string
  proof?: GoalEvidence[]
  constraints?: string[]
  plan_ref?: string
  mode?: string
  status: string
  status_reason?: string
  round: number
  max_rounds: number
  max_minutes: number
  verify_result?: string
  pause_reason?: string
  last_verdict?: string
  last_reason?: string
  last_missing?: string[]
  rounds?: { n: number; verdict: string; files: number; at: string }[]
  result?: { verdict: string; reason: string; rounds: number; minutes: number; at: string }
  no_progress_rounds?: number
  started_at?: string
  ended_at?: string
  next_round_at?: string
  /** "running" while a round is dispatched; "idle" when the queue is free. */
  queue_state?: string
  /** Rounds that ended without a report (provider timeout, killed container). */
  failures?: number
  last_error?: string
  updated_at?: string
}

export type DraftView = {
  draft: Goal
  verdict: GoalVerdict
  /** What the last write actually stored, per check (see the workspace). */
  stored?: Record<string, string>
}

function base(): string {
  return getHost().api.bases.workspace
}

/** createDraft opens (or returns) the conversation's unfinished draft. */
export function createDraft(
  agentId: string,
  sessionKey: string,
  planRef?: string,
  condition?: string,
): Promise<DraftView> {
  return getHost().api.post<DraftView>(
    '/goals/drafts',
    {
      agent_id: agentId,
      session_key: sessionKey,
      origin: planRef ? 'plan' : 'manual',
      plan_ref: planRef,
      condition,
    },
    base(),
  )
}

/** answerDraft fills one of the six checks (the card's inline edit). */
export function answerDraft(id: string, check: string, value: string): Promise<DraftView> {
  return answerDrafts(id, [{ check, value }])
}

/** DraftAnswer is one entry of a round: a check and what the user said. */
export type DraftAnswer = { check: string; value: string | string[] }

/** answerDrafts writes one round of answers in one request. */
export function answerDrafts(id: string, answers: DraftAnswer[]): Promise<DraftView> {
  return getHost().api.post<DraftView>(
    `/goals/drafts/${encodeURIComponent(id)}/answers`,
    { answers },
    base(),
  )
}

/** getDraft reads the draft as it is now; polling it keeps the card current. */
export function getDraft(id: string): Promise<DraftView> {
  return getHost().api.get<DraftView>(`/goals/drafts/${encodeURIComponent(id)}`, base())
}

/** patchDraft edits several fields at once (title, condition, constraints…). */
export function patchDraft(id: string, patch: Record<string, unknown>): Promise<DraftView> {
  return getHost().api.patch<DraftView>(`/goals/drafts/${encodeURIComponent(id)}`, patch, base())
}

/** startDraft runs the six checks and, when they pass, starts the first round. */
export function startDraft(id: string): Promise<Goal> {
  return getHost().api.post<Goal>(`/goals/drafts/${encodeURIComponent(id)}/start`, {}, base())
}

export function getGoal(id: string): Promise<Goal> {
  return getHost().api.get<Goal>(`/goals/${encodeURIComponent(id)}`, base())
}

/** listGoals returns the caller's goals, newest first. */
export function listGoals(): Promise<{ goals: Goal[] }> {
  return getHost().api.get<{ goals: Goal[] }>('/goals', base())
}

export function listGoalsForSession(sessionKey: string): Promise<{ goals: Goal[] }> {
  const path = goalsRequestPath(sessionKey)
  if (!path) {
    return Promise.resolve({ goals: [] })
  }
  return getHost().api.get<{ goals: Goal[] }>(path, base())
}

/** goalsRequestPath is the request's path, or null when there is nothing to ask.
 *
 * A conversation without a key has no goals. Sending `session_key=` would ask
 * the server for "everything" and paint another conversation's progress here.
 */
export function goalsRequestPath(sessionKey: string): string | null {
  const key = sessionKey.trim()
  if (!key) return null
  return `/goals?session_key=${encodeURIComponent(key)}`
}

/** pickGoalForSession is the pure form of the rule above, for tests. */
export function pickGoalForSession(goals: Goal[], sessionKey: string): Goal | null {
  if (!sessionKey.trim()) return null
  return goals.find((g) => goalIsActive(g)) ?? goals[0] ?? null
}

/** deleteGoal removes a goal outright (any status, confirmed by the caller). */
export function deleteGoal(id: string): Promise<void> {
  return getHost().api.del<void>(`/goals/${encodeURIComponent(id)}`, base())
}

export function pauseGoal(id: string): Promise<{ status: string }> {
  return getHost().api.post<{ status: string }>(`/goals/${encodeURIComponent(id)}/pause`, {}, base())
}

export function resumeGoal(id: string): Promise<{ status: string }> {
  return getHost().api.post<{ status: string }>(`/goals/${encodeURIComponent(id)}/resume`, {}, base())
}

/** retryGoal puts a goal back in the queue now, paused or stuck mid-round. */
export function retryGoal(id: string): Promise<{ status: string }> {
  return getHost().api.post<{ status: string }>(`/goals/${encodeURIComponent(id)}/retry`, {}, base())
}

export function cancelGoal(id: string): Promise<{ status: string }> {
  return getHost().api.post<{ status: string }>(`/goals/${encodeURIComponent(id)}/cancel`, {}, base())
}

export function updateBudget(id: string, maxRounds: number, maxMinutes: number): Promise<unknown> {
  return getHost().api.post(`/goals/${encodeURIComponent(id)}/budget`, { max_rounds: maxRounds, max_minutes: maxMinutes }, base())
}

/** goalIsActive reports whether the goal still moves on its own. */
export function goalIsActive(g: Goal): boolean {
  return g.status === 'running' || g.status === 'verifying' || g.status === 'cancelling'
}

/**
 * goalIsInterrupted reports a round that ended without a report and is waiting
 * to be retried: the goal still says running (the scheduler owns the retry),
 * but at least one failure is recorded, so the card must say so instead of
 * pretending the round is in progress.
 */
export function goalIsInterrupted(g: Goal | null | undefined): boolean {
  if (!g) return false
  if (g.status !== 'running' && g.status !== 'verifying') return false
  return (g.failures ?? 0) > 0
}

/** goalStatusLabel is the one-line state a task row shows.
 *
 * It takes the translator because this module has no React context: the labels
 * used to be hard-coded Chinese, so an English console showed Chinese here. A
 * parked goal keeps the server's own reason; everything else is a key. */
export function goalStatusLabel(g: Goal, t: (key: string, options?: Record<string, unknown>) => string): string {
  switch (g.status) {
    case 'running':
      return t('goal.statusLabel.running', { defaultValue: '第 {{round}} 轮', round: g.round + 1 })
    case 'paused':
      return g.status_reason || t('goal.statusLabel.paused', { defaultValue: '已暂停' })
    case 'cancelled':
      return t('goal.statusLabel.cancelled', { defaultValue: '已叫停' })
    default:
      return t(`goal.statusLabel.${g.status}`, { defaultValue: g.status })
  }
}

/** forkGoal copies a goal into a new draft with a different condition. */
export function forkGoal(id: string, condition?: string): Promise<DraftView> {
  return getHost().api.post<DraftView>(
    `/goals/${encodeURIComponent(id)}/fork`,
    { condition },
    base(),
  )
}

export type CronTask = {
  id: string
  name: string
  enabled: boolean
  schedule?: string
  next_run_at_ms?: number
}

/** listCronTasks reads one agent's scheduled tasks (read-only, see the panel). */
export function listCronTasks(agentId: string): Promise<{ tasks: CronTask[] }> {
  return getHost().api.get<{ tasks: CronTask[] }>(
    `/goals/cron?agent_id=${encodeURIComponent(agentId)}`,
    base(),
  )
}
