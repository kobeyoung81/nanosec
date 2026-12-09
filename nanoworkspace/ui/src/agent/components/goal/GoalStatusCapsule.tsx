// The conversation's work state, as one capsule (product §5.6 / §5.8).
//
// It replaces three side-by-side controls — the plan button, the goal row and the
// todo counter — which together needed 434px in a 390px row and ran under the
// centred "jump to latest" arrow. One capsule, one popover: the state stays on
// the row, everything else is one click away.

import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown, CirclePause, CirclePlay, ClipboardList, ListChecks, Target, XCircle } from 'lucide-react'

import { Button } from '../ui/button'
import { cn } from '../../lib/utils'
import type { TodoItem } from '../../hooks/useAgent'
import { goalIsInterrupted, type Goal } from '../../lib/goalApi'
import { verdictLabel } from '../../lib/goalText'

export type PlanSummaryProp = { title: string; total: number; shown: string[]; rest: number } | null

type Props = {
  /** The plan this conversation last wrote, before any goal exists. */
  plan?: { ready?: boolean; busy?: boolean; steps?: number; summary?: PlanSummaryProp }
  goal?: Goal | null
  todos: TodoItem[]
  /** The running round is blocked on a question the reader has to answer. */
  waiting?: boolean
  busy?: boolean
  onPause: () => void
  onResume: () => void
  /** Put a round that died back in the queue now (paused or stuck). */
  onRetry: () => void
  onCancel: () => void
  onCreateGoal: () => void
  onOpenTasks: () => void
  onAnswer?: () => void
}

const TODOS_SHOWN = 5

export function GoalStatusCapsule({
  plan,
  goal,
  todos,
  waiting,
  busy,
  onPause,
  onResume,
  onRetry,
  onCancel,
  onCreateGoal,
  onOpenTasks,
  onAnswer,
}: Props) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const rootRef = useRef<HTMLDivElement | null>(null)
  const buttonRef = useRef<HTMLButtonElement | null>(null)

  // Escape and a click outside both close the popover; focus goes back to the
  // capsule so the keyboard user is where they were.
  useEffect(() => {
    if (!open) {
      return
    }
    const onDown = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false)
      }
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        buttonRef.current?.focus()
      }
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  const done = todos.filter((todo) => todo.status === 'completed').length
  const total = todos.length
  const running = goal?.status === 'running' || goal?.status === 'verifying'
  const paused = goal?.status === 'paused'
  const planReady = plan?.ready || plan?.busy
  const kind: 'waiting' | 'goal' | 'plan' | 'none' = waiting && running ? 'waiting' : goal ? 'goal' : planReady ? 'plan' : 'none'
  // A round that ended without a report keeps the goal running (the queue is
  // free and a retry is scheduled), so the label must say that instead of
  // pretending round N is in progress.
  const interrupted = goalIsInterrupted(goal)

  if (kind === 'none') {
    return null
  }

  const rounds = goal ? { round: goal.round + 1, max: goal.max_rounds } : null
  // A count of zero is noise: "待办 0/0" only made the capsule wider than the
  // row could spare. The todo segment appears once there is something to count.
  const label =
    kind === 'waiting' && rounds
      ? t('goal.capsule.waiting', { defaultValue: '等你回答 · 第 {{round}}/{{max}} 轮', ...rounds })
      : kind === 'goal' && rounds && interrupted
        ? t('goal.capsule.interrupted', { defaultValue: '本轮中断 · 等待重试' })
      : kind === 'goal' && rounds
        ? total > 0
          ? t('goal.capsule.goal', { defaultValue: '第 {{round}}/{{max}} 轮 · 待办 {{done}}/{{total}}', ...rounds, done, total })
          : t('goal.status.rounds', { defaultValue: '第 {{round}}/{{max}} 轮', ...rounds })
        : total > 0
          ? t('goal.capsule.plan', { defaultValue: '计划 · 待办 {{done}}/{{total}}', done, total })
          : t('goal.status.plan', { defaultValue: '计划' })

  const pct = goal && goal.max_rounds > 0 ? Math.min(100, Math.round(((goal.round + 1) / goal.max_rounds) * 100)) : 0
  const verdict = goal?.last_verdict && goal.last_verdict !== 'met' ? verdictLabel(goal.last_verdict, t) : ''
  const planTitle = plan?.summary?.title || t('goal.status.plan', { defaultValue: '计划' })

  return (
    <div ref={rootRef} className="relative flex items-center" data-goal-status={kind}>
      <button
        ref={buttonRef}
        type="button"
        onClick={() => setOpen((value) => !value)}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={label}
        data-goal-capsule
        className={cn(
          'inline-flex h-6 max-w-[13rem] items-center gap-1.5 rounded-full border bg-muted/50 px-2 text-[11px] transition-colors',
          open ? 'border-primary/60 text-foreground' : 'text-muted-foreground hover:text-foreground',
          kind === 'waiting' && 'border-amber-500/50 text-amber-600',
        )}
      >
        {kind === 'plan' ? (
          <ClipboardList className="size-3 shrink-0" />
        ) : (
          <Target className="size-3 shrink-0" />
        )}
        <span className="truncate">{label}</span>
        <ChevronDown className={cn('size-3 shrink-0 transition-transform', open && 'rotate-180')} />
      </button>

      {open ? (
        <div
          role="dialog"
          aria-label={t('goal.capsule.dialog', { defaultValue: '目标与待办' })}
          className="absolute bottom-full right-0 z-30 mb-1 w-80 max-w-[calc(100vw-2rem)] rounded-md border bg-card p-2 text-xs shadow-md"
          data-goal-capsule-panel
        >
          {kind === 'waiting' ? (
            <div className="space-y-2">
              <p className="text-muted-foreground">
                {t('goal.capsule.waitingHint', { defaultValue: '这一轮在等你回答；等待不计入预算。' })}
              </p>
              <div className="flex gap-1.5">
                <Button type="button" size="sm" className="h-6 px-2" onClick={() => onAnswer?.()} data-goal-capsule-answer>
                  {t('goal.banner.answer', { defaultValue: '去回答' })}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 text-destructive hover:text-destructive"
                  onClick={onCancel}
                  disabled={busy}
                >
                  {t('goal.banner.cancel', { defaultValue: '叫停' })}
                </Button>
              </div>
            </div>
          ) : null}

          {kind === 'goal' && goal ? (
            <div className="space-y-2">
              {interrupted ? (
                <div className="flex items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/5 px-2 py-1.5">
                  <span className="min-w-0 truncate text-amber-700" title={goal.last_error}>
                    {t('goal.capsule.interruptedHint', {
                      defaultValue: '本轮中断{{reason}}；已暂停重试，可立即重试',
                      reason: goal.last_error ? `（${goal.last_error}）` : '',
                    })}
                  </span>
                  <Button type="button" size="sm" className="h-6 shrink-0 px-2" onClick={onRetry} disabled={busy} data-goal-capsule-retry>
                    {t('goal.capsule.retry', { defaultValue: '立即重试' })}
                  </Button>
                </div>
              ) : null}
              <div className="flex items-center gap-2 text-muted-foreground">
                <span className="h-1 flex-1 overflow-hidden rounded-full bg-muted">
                  <span className="block h-full rounded-full bg-primary" style={{ width: `${pct}%` }} />
                </span>
                <span className="tabular-nums">{pct}%</span>
              </div>
              {verdict ? <p className="truncate text-amber-600" title={goal.last_reason}>{verdict}</p> : null}
              <div className="flex gap-1.5">
                {running ? (
                  <Button type="button" size="sm" variant="ghost" className="h-6 px-2" onClick={onPause} disabled={busy}>
                    <CirclePause className="size-3" />
                    {t('goal.banner.pause', { defaultValue: '暂停' })}
                  </Button>
                ) : null}
                {paused ? (
                  <Button type="button" size="sm" variant="ghost" className="h-6 px-2" onClick={onResume} disabled={busy}>
                    <CirclePlay className="size-3" />
                    {t('goal.banner.resume', { defaultValue: '继续' })}
                  </Button>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 text-destructive hover:text-destructive"
                  onClick={onCancel}
                  disabled={busy}
                >
                  <XCircle className="size-3" />
                  {t('goal.banner.cancel', { defaultValue: '叫停' })}
                </Button>
              </div>
            </div>
          ) : null}

          {kind === 'plan' && planReady ? (
            <div>
              <p className="flex items-center gap-1 font-medium" title={planTitle}>
                <ClipboardList className="size-3 shrink-0" aria-hidden />
                <span className="truncate">{planTitle}</span>
              </p>
              {(plan?.summary?.shown.length ?? 0) > 0 ? (
                <ol className="mt-1 list-decimal space-y-0.5 pl-4">
                  {plan?.summary?.shown.map((step, index) => (
                    <li key={index} className="truncate" title={step}>
                      {step}
                    </li>
                  ))}
                </ol>
              ) : null}
              {(plan?.summary?.rest ?? 0) > 0 ? (
                <p className="mt-1 text-muted-foreground">
                  {t('goal.status.moreSteps', { defaultValue: '…还有 {{n}} 步', n: plan?.summary?.rest ?? 0 })}
                </p>
              ) : null}
              <Button
                type="button"
                size="sm"
                className="mt-2 h-6 w-full px-2"
                onClick={onCreateGoal}
                data-goal-capsule-create
              >
                {t('goal.capsule.create', { defaultValue: '生成长程目标' })}
              </Button>
            </div>
          ) : null}

          {total > 0 ? (
            <div className="mt-2 border-t pt-1.5">
              <p className="mb-1 flex items-center gap-1 text-muted-foreground">
                <ListChecks className="size-3" />
                {t('goal.capsule.todos', { defaultValue: '待办' })}
                <span className="ml-auto tabular-nums">
                  {done}/{total}
                </span>
              </p>
              <ul className="space-y-0.5">
                {todos.slice(0, TODOS_SHOWN).map((todo, index) => (
                  <li key={index} className="flex items-start gap-1.5" title={todo.content}>
                    <span
                      className={cn(
                        'mt-1 size-1.5 shrink-0 rounded-full',
                        todo.status === 'completed'
                          ? 'bg-emerald-500'
                          : todo.status === 'in_progress'
                            ? 'animate-pulse bg-primary'
                            : 'bg-muted-foreground/40',
                      )}
                    />
                    <span
                      className={cn(
                        'min-w-0 flex-1 truncate',
                        todo.status === 'completed' && 'text-muted-foreground line-through',
                      )}
                    >
                      {todo.content}
                    </span>
                  </li>
                ))}
              </ul>
              {total > TODOS_SHOWN ? (
                <p className="mt-1 text-muted-foreground">
                  {t('goal.status.moreSteps', { defaultValue: '…还有 {{n}} 步', n: total - TODOS_SHOWN })}
                </p>
              ) : null}
            </div>
          ) : null}

          <button
            type="button"
            onClick={onOpenTasks}
            className="mt-2 w-full border-t pt-1.5 text-left text-[11px] text-primary"
            data-goal-capsule-tasks
          >
            {t('goal.status.openTasks', { defaultValue: '打开任务面板' })}
          </button>
        </div>
      ) : null}
    </div>
  )
}
