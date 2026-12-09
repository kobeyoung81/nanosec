// The goal banner: the conversation's long-running goal, one line plus controls.
//
// It polls the same endpoints the panel uses (design §B4): 5 seconds, no SSE in
// P0. The banner is the answer to "why is this conversation busy without me
// typing?" — so it always shows the state, the round and the last verdict, and it
// carries the three controls that have to be reachable without leaving the chat.

import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, ArrowRight, ChevronDown, ChevronUp, CirclePause, CirclePlay, Target, XCircle } from 'lucide-react'

import { readState, writeState } from '../../lib/clientState'
import { loadedFor } from '../../lib/loadedFor'
import { Button } from '../ui/button'
import { GoalEndCard } from './GoalEndCard'
import { GoalConfirmSheet, type ConfirmKind } from './GoalConfirmSheet'
import { GoalRoundsDetail } from './GoalRoundsDetail'
import { displayTitle } from '../../lib/goalText'
import {
  cancelGoal,
  goalIsActive,
  forkGoal,
  listGoalsForSession,
  pauseGoal,
  resumeGoal,
  type Goal,
} from '../../lib/goalApi'

const POLL_MS = 5000

/** How many dismissed goal ids are kept. Old ones fall off the end. */
const DISMISSED_MAX = 50

function parseDismissedIds(raw: unknown): string[] | null {
  if (!Array.isArray(raw)) return null
  return raw.filter((id): id is string => typeof id === 'string').slice(0, DISMISSED_MAX)
}

/** The ending a reader may put away: it is over, not parked. */
function dismissable(status: string): boolean {
  return status === 'achieved' || status === 'failed' || status === 'cancelled'
}

type Props = {
  sessionKey: string
  /** The round is blocked on a question the reader has to answer. */
  waiting?: boolean
  onAnswer?: () => void
  // The transcript, so a round card can show that round's own report.
  messages?: ReadonlyArray<{ role: string; kind?: string; tools?: { name: string; args: string; result: string }[] }>
}

/** GoalBanner shows the newest goal of this conversation. */
export function GoalBanner({ sessionKey, messages, waiting, onAnswer }: Props) {
  const { t } = useTranslation()
  // The goals and the conversation they belong to. A bare list is not enough:
  // switching tabs changes the key a render *after* the switch, and rendering the
  // old conversation's goal for that frame painted a goal bar onto a conversation
  // that never had one.
  const [loaded, setLoaded] = useState<{ key: string; value: Goal[] } | null>(null)
  const [open, setOpen] = useState(false)
  // Which finished goals the reader has put away. Kept per user (client state), so
  // a refresh does not bring the ending back.
  const [dismissed, setDismissed] = useState<string[]>(() =>
    readState('dismissedGoals', undefined, parseDismissedIds, []),
  )
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState<ConfirmKind | null>(null)

  // The status capsule asks for pause and stop through events so there is one
  // confirmation sheet (this one) instead of a second inside the popover.
  useEffect(() => {
    const onPause = () => setConfirming('pause')
    const onCancel = () => setConfirming('cancel')
    window.addEventListener('goal:pause-request', onPause)
    window.addEventListener('goal:cancel-request', onCancel)
    return () => {
      window.removeEventListener('goal:pause-request', onPause)
      window.removeEventListener('goal:cancel-request', onCancel)
    }
  }, [])

  const refresh = useCallback(async () => {
    try {
      const res = await listGoalsForSession(sessionKey)
      // Tagged with the key the answer belongs to: a slow reply for the previous
      // conversation must not be shown as this one's.
      setLoaded({ key: sessionKey, value: res.goals ?? [] })
    } catch {
      // A banner that cannot be read is better absent than red: the poller
      // retries, and a stopped workspace must not paint the chat with errors.
    }
  }, [sessionKey])

  useEffect(() => {
    let cancelled = false
    const tick = async () => {
      if (cancelled) return
      await refresh()
    }
    void tick()
    const timer = window.setInterval(tick, POLL_MS)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [refresh])

  const goals = loadedFor(loaded, sessionKey)

  const goal = useMemo(() => {
    if (!goals || goals.length === 0) return null
    // The banner speaks for what is moving; a finished goal stays visible only
    // while it is the newest thing in the conversation.
    return goals.find(goalIsActive) ?? goals[0]
  }, [goals])

  const dismiss = (id: string) => {
    const next = [id, ...dismissed.filter((each) => each !== id)].slice(0, DISMISSED_MAX)
    setDismissed(next)
    writeState('dismissedGoals', undefined, next)
  }

  if (!goal || goal.status === 'draft') {
    return null
  }
  // A goal that ended and was put away stays away across reloads. A parked goal
  // (paused / stuck / budget) is never dismissable: its banner carries the way
  // back in (继续 / 加预算).
  if (dismissable(goal.status) && dismissed.includes(goal.id)) {
    return null
  }

  const minutes = goal.started_at
    ? Math.max(0, Math.round((Date.now() - new Date(goal.started_at).getTime()) / 60000))
    : 0

  const act = async (fn: (id: string) => Promise<unknown>) => {
    setBusy(true)
    try {
      await fn(goal.id)
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const pausable = goal.status === 'running' || goal.status === 'verifying'
  const resumable = goal.status === 'paused'
  const cancellable = goalIsActive(goal)

  const finished = goal.status === 'achieved' || goal.status === 'failed' || goal.status === 'cancelled'
  const parked = goal.status === 'paused'
  // Once the end card is on screen it owns the words and the actions; the bar
  // keeps the state only, so the same sentence is not printed twice (product §5.4).
  const settled = finished || parked

  return (
    <div
      className={`border-b bg-muted/30 px-3 text-xs ${settled ? 'py-1' : 'py-1.5'}`}
      data-goal-banner={goal.status}
      data-goal-banner-compact={settled ? '' : undefined}
    >
      <div className="flex flex-wrap items-center gap-2">
        <Target className="size-3.5 shrink-0 text-primary" />
        {/* The four states and their wording are product §5.9; the icons are the
            placeholders from that table. */}
        <span className="font-medium" data-goal-banner-status>
          {waiting && goal.status === 'running'
            ? t('goal.bar.waiting', {
                defaultValue: '⏸ 等你回答 · 第 {{round}}/{{max}} 轮',
                round: goal.round + 1,
                max: goal.max_rounds,
              })
            : goal.status === 'running' || goal.status === 'verifying'
            ? t('goal.bar.running', {
                defaultValue: '目标进行中 · 第 {{round}}/{{max}} 轮 · {{minutes}} 分钟',
                round: goal.round + 1,
                max: goal.max_rounds,
                minutes,
              })
            : goal.status === 'paused'
              ? t('goal.bar.paused', { defaultValue: '已暂停 · {{reason}}', reason: goal.status_reason || '—' })
              : goal.status === 'cancelling'
                ? t('goal.bar.cancelling', { defaultValue: '正在停止…' })
                : goal.status === 'achieved'
                  ? t('goal.bar.achieved', {
                      defaultValue: '已达成 · {{round}} 轮 · {{minutes}} 分钟',
                      round: goal.result?.rounds ?? goal.round,
                      minutes: goal.result?.minutes ?? minutes,
                    })
                  : goal.status === 'failed'
                    ? t('goal.bar.failed', { defaultValue: '✕ 做不到 · {{reason}}', reason: goal.status_reason || '—' })
                    : t('goal.bar.cancelled', {
                        defaultValue: '已叫停 · 完成 {{round}} 轮',
                        round: goal.round,
                      })}
        </span>
        {/* The phone keeps one line: the state, the round and the controls
            collapse into ⋯ (product §5.8). */}
        {settled ? null : (
          <span className="hidden min-w-0 flex-1 truncate text-muted-foreground sm:inline" title={displayTitle(goal)}>
            {displayTitle(goal) || t('goal.untitled', { defaultValue: '未命名目标' })}
          </span>
        )}
        <span className="ml-auto flex items-center gap-1">
          {waiting && !settled ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 px-1.5"
              onClick={() => onAnswer?.()}
              data-goal-banner-answer
            >
              <ArrowRight className="size-3.5" />
              {t('goal.banner.answer', { defaultValue: '去回答' })}
            </Button>
          ) : null}
          {!settled && pausable ? (
            <Button
              size="sm"
              variant="ghost"
              className="h-6 px-1.5"
              disabled={busy}
              onClick={() => setConfirming('pause')}
              data-goal-action="pause"
            >
              <CirclePause className="size-3.5" />
              {t('goal.banner.pause', { defaultValue: '暂停' })}
            </Button>
          ) : null}
          {!settled && resumable ? (
            <Button
              size="sm"
              variant="ghost"
              className="h-6 px-1.5"
              disabled={busy}
              onClick={() => act(resumeGoal)}
              data-goal-action="resume"
            >
              <CirclePlay className="size-3.5" />
              {t('goal.banner.resume', { defaultValue: '继续' })}
            </Button>
          ) : null}
          {!settled && cancellable ? (
            <Button
              size="sm"
              variant="ghost"
              className="h-6 px-1.5 text-destructive hover:text-destructive"
              disabled={busy}
              onClick={() => setConfirming('cancel')}
              data-goal-action="cancel"
            >
              <XCircle className="size-3.5" />
              {t('goal.banner.cancel', { defaultValue: '叫停' })}
            </Button>
          ) : null}
          <Button size="sm" variant="ghost" className="h-6 px-1" onClick={() => setOpen((v) => !v)} data-goal-banner-toggle>
            {open ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />}
          </Button>
        </span>
      </div>

      {confirming ? (
        <GoalConfirmSheet
          kind={confirming}
          onClose={() => setConfirming(null)}
          onConfirm={() => {
            const kind = confirming
            setConfirming(null)
            void act(kind === 'pause' ? pauseGoal : cancelGoal)
          }}
        />
      ) : null}

      {finished || parked ? (
        <div className="-mx-3 -mb-1.5">
          <GoalEndCard
            goal={goal}
            onResume={() => void act(resumeGoal)}
            onFork={() => void act(async (id) => forkGoal(id))}
            onExpandRounds={() => setOpen(true)}
            onDismiss={() => dismiss(goal.id)}
          />
        </div>
      ) : null}

      {open ? (
        <div className="mt-1.5 space-y-1 border-t pt-1.5" data-goal-rounds>
          {goal.status_reason ? <div className="text-muted-foreground">{goal.status_reason}</div> : null}
          <GoalRoundsDetail rounds={goal.rounds ?? []} messages={messages} />
          {goal.result ? (
            <div className="flex items-start gap-1 text-muted-foreground">
              <AlertTriangle className="mt-0.5 size-3 shrink-0" />
              <span>
                {goal.result.verdict} · {goal.result.reason} · {goal.result.rounds} 轮 / {goal.result.minutes} 分钟
              </span>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
