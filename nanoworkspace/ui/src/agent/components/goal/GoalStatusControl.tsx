// The execution-status control (product §5.6).
//
// One position, two subjects: with a goal it is the goal's state; with only a
// plan it is the plan's state; with neither it is absent. It replaces the old
// "待办 n/m" counter — progress must not be recorded by the party being judged.

import { useCallback, useEffect, useState } from 'react'

import type { TodoItem } from '../../hooks/useAgent'
import { goalIsActive, listGoalsForSession, pickGoalForSession, resumeGoal, retryGoal, type Goal } from '../../lib/goalApi'
import { loadedFor } from '../../lib/loadedFor'
import type { PlanSummary } from '../../lib/planCard'
import { GoalStatusCapsule } from './GoalStatusCapsule'

const POLL_MS = 5000

type Props = {
  sessionKey: string
  /** Plan state for the moment before a goal exists (product §5.6 form B). */
  planReady?: boolean
  planBusy?: boolean
  /** How many steps the plan has, for "计划 · 7 步（参考）". 0 hides the count. */
  planSteps?: number
  /** The plan the summary panel shows (title, the first steps, how many are left). */
  planSummary?: PlanSummary | null
  /** Reports whether a goal exists, so the caller can hide the todo counter. */
  onActiveChange?: (active: boolean) => void
  /** Reports the goal itself: the composer needs its id to address a manual
   *  message to the current round, and the error card needs it to retry. */
  onGoalChange?: (goal: Goal | null) => void
  /** Opens the tasks panel (product §5.6, form A). */
  onOpenTasks?: () => void
  /** The reader's todo list, shown inside the capsule (product §5.6). */
  todos?: TodoItem[]
  /** The running round is blocked on a question the reader has to answer. */
  waiting?: boolean
  /** Jump to that question (product §5.8). */
  onAnswer?: () => void
}

export function GoalStatusControl({
  sessionKey,
  planReady,
  planBusy,
  planSteps,
  planSummary,
  onActiveChange,
  onGoalChange,
  onOpenTasks,
  todos = [],
  waiting,
  onAnswer,
}: Props) {
  // Keyed by conversation: without the tag, switching tabs rendered the previous
  // conversation's goal for a frame, which also locked the composer for that frame.
  const [loaded, setLoaded] = useState<{ key: string; value: Goal | null } | null>(null)
  const [busy, setBusy] = useState(false)

  const refresh = useCallback(async () => {
    if (!sessionKey.trim()) {
      // No conversation key yet: there cannot be a goal, and asking would return
      // every goal the user owns.
      setLoaded({ key: sessionKey, value: null })
      return
    }
    try {
      const res = await listGoalsForSession(sessionKey)
      setLoaded({ key: sessionKey, value: pickGoalForSession(res.goals ?? [], sessionKey) })
    } catch {
      // Keep the last answer: a failed poll is not a reason to drop the control.
    }
  }, [sessionKey])

  useEffect(() => {
    let cancelled = false
    const tick = async () => {
      if (!cancelled) await refresh()
    }
    void tick()
    const timer = window.setInterval(tick, POLL_MS)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [refresh])


  // Only a goal that still moves on its own takes the composer over. A draft is
  // not a goal yet, and a paused or finished one is not running: the reader can
  // talk to the agent again. Leaving those locked kept build/plan switched off
  // after the goal had already ended, with no way back to a normal conversation.
  const goal = loadedFor(loaded, sessionKey)
  const active = goal !== null && goalIsActive(goal)

  useEffect(() => {
    onActiveChange?.(active)
  }, [active, onActiveChange])

  // Identity plus the fields the composer/error card branch on: the goal object
  // itself is rebuilt every poll, so depending on it would re-render the pane
  // every five seconds.
  useEffect(() => {
    onGoalChange?.(goal)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [goal?.id, goal?.status, goal?.round, goal?.failures, goal?.queue_state, onGoalChange])

  const act = async (fn: (id: string) => Promise<unknown>) => {
    if (!goal) return
    setBusy(true)
    try {
      await fn(goal.id)
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  // The capsule owns the popover; this control keeps the data and the actions.
  // Pause and stop go through the banner's confirmation sheet, so one place asks
  // "are you sure" rather than two.
  return (
    <GoalStatusCapsule
      plan={{ ready: planReady, busy: planBusy, steps: planSteps, summary: planSummary ?? null }}
      goal={goal && active ? goal : null}
      todos={todos}
      waiting={waiting}
      busy={busy}
      onPause={() => window.dispatchEvent(new CustomEvent('goal:pause-request'))}
      onResume={() => void act(resumeGoal)}
      onRetry={() => void act(retryGoal)}
      onCancel={() => window.dispatchEvent(new CustomEvent('goal:cancel-request'))}
      onCreateGoal={() => window.dispatchEvent(new CustomEvent('goal:create'))}
      onOpenTasks={() => onOpenTasks?.()}
      onAnswer={() => onAnswer?.()}
    />
  )
}
