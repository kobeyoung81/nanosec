// A channel's header: its name, its people and the number of answers still
// owed.
//
// It is a component of its own because the header is the one region a channel
// does not share with the single-agent chat (design §5: same regions, only the
// header, the author line and the composer differ). Everything else on the page
// is the chat's own rendering.
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ListTree, Loader2, Target, Users } from 'lucide-react'

import { Button } from '../ui/button'
import type { Thread } from '../../lib/threads'
import { goalStatusLabel, type Goal } from '../../lib/goalApi'
import { ChannelMembersList } from './ChannelMembers'
import { TopicSwitcher } from './TopicSwitcher'

export function ChannelHeader({
  thread,
  pending,
  progress,
  warn,
  busy,
  names,
  onTogglePause,
  channelID,
  currentTopicID,
  task,
  hasProcess,
  onOpenTask,
  onOpenProcess,
}: {
  thread: Thread
  /** How many agents still owe an answer. */
  pending: number
  /** The round's capsule: done counts replies and silences alike (界面 §5 图 5-1). */
  progress: { done: number; total: number }
  /** Somebody was named and stayed silent: the capsule turns to the warning colour. */
  warn: boolean
  busy: boolean
  /** Agent id → display name, for the roster's labels. */
  names: Map<string, string>
  /** Pause or resume one member in this group chat. */
  onTogglePause: (agentID: string, paused: boolean) => void
  /** The channel this topic belongs to; the topic drawer needs it. */
  channelID?: string
  currentTopicID: string
  /** The goal this topic belongs to, if it claimed one (the doc's task_ref). */
  task?: Goal | null
  /** The current round has a human message, so its private threads exist. */
  hasProcess?: boolean
  onOpenTask?: () => void
  onOpenProcess?: () => void
}) {
  const { t } = useTranslation()
  const agents = thread.members.filter((m) => m.kind === 'agent').length

  // The roster is a drawer under this header, not a panel: one click, no tab
  // spent, and a phone keeps its whole height for the conversation. A click
  // outside or Escape closes it; the pause switches inside must not.
  const [membersOpen, setMembersOpen] = useState(false)
  const membersRef = useRef<HTMLDivElement | null>(null)
  useEffect(() => {
    if (!membersOpen) {
      return
    }
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Element | null
      if (membersRef.current?.contains(target as Node)) {
        return
      }
      if (target?.closest('[data-members-trigger]')) {
        return
      }
      setMembersOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setMembersOpen(false)
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [membersOpen])
  return (
    <header className="relative flex h-12 shrink-0 items-center gap-2 border-b px-3" data-channel-header="">
      <span className="truncate text-sm font-medium">{thread.title || t('channel.untitled')}</span>
      {thread.dm ? (
        <span
          className="shrink-0 rounded bg-muted px-1 text-[10px] text-muted-foreground"
          data-agent-dm=""
          title={t('channel.dmHint', { defaultValue: '两个智能体之间的私聊；你是旁观者' })}
        >
          {t('channel.dm', { defaultValue: '私聊' })}
        </span>
      ) : null}
      <span className="text-xs text-muted-foreground" data-member-count="">
        {t('channel.memberCount', { count: thread.members.length })}
      </span>
      {progress.total > 0 ? (
        <span
          data-round-progress=""
          data-warn={warn ? '1' : undefined}
          className={
            warn
              ? 'rounded-full border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-[11px] tabular-nums text-amber-700'
              : 'rounded-full border px-2 py-0.5 text-[11px] tabular-nums text-muted-foreground'
          }
        >
          {t('channel.round', {
            defaultValue: '本轮 {{done}} / {{total}}',
            done: progress.done,
            total: progress.total,
          })}
        </span>
      ) : null}
      {pending > 0 ? (
        <span className="flex items-center gap-1 text-xs text-muted-foreground" data-channel-pending={pending}>
          <Loader2 className="h-3 w-3 animate-spin" />
          {t('channel.pendingAnswers', { count: pending, defaultValue: '{{count}} 个智能体正在回复' })}
        </span>
      ) : null}
      <div className="ml-auto flex items-center gap-1">
        <TopicSwitcher channelID={channelID} current={currentTopicID} />
        {/* The topic's task, one value on the topic itself (task_ref). The chip
            is the reader's door into the task panel. */}
        {task ? (
          <button
            type="button"
            data-task-chip=""
            onClick={onOpenTask}
            title={task.title}
            className="flex items-center gap-1 rounded-full border border-primary/30 bg-primary/5 px-2 py-0.5 text-[11px] text-foreground hover:bg-primary/10"
          >
            <Target className="h-3 w-3" />
            {t('channel.task', { defaultValue: '任务' })} · {goalStatusLabel(task, t)}
          </button>
        ) : null}
        {hasProcess ? (
          <Button
            variant="ghost"
            size="sm"
            className="h-7 gap-1.5"
            onClick={onOpenProcess}
            data-process-open=""
          >
            <ListTree className="h-3.5 w-3.5" />
            {t('channel.process', { defaultValue: '过程' })}
          </Button>
        ) : null}
        {/* The roster opens under this button: the names live one click away
            without spending a panel (or a phone tab) on them. */}
        <Button
          variant={membersOpen ? 'secondary' : 'ghost'}
          size="sm"
          className="h-7 gap-1.5"
          onClick={() => setMembersOpen((open) => !open)}
          aria-label={t('channel.openMembers')}
          aria-expanded={membersOpen}
          data-members-trigger=""
        >
          <Users className="h-3.5 w-3.5" />
          {agents}
        </Button>
      </div>
      {membersOpen ? (
        <div
          ref={membersRef}
          data-channel-members-panel=""
          className="absolute right-3 top-full z-40 mt-1 w-[min(20rem,calc(100vw-1.5rem))] max-h-[min(60dvh,20rem)] overflow-y-auto overscroll-contain rounded-md border bg-popover p-1 shadow-md"
        >
          <div className="flex items-center justify-between gap-2 px-2 py-1 text-[11px] text-muted-foreground">
            <span className="min-w-0 truncate">{thread.title || t('channel.untitled')}</span>
            <span className="shrink-0 tabular-nums" data-member-count="">
              {t('channel.memberCount', { count: thread.members.length })}
            </span>
          </div>
          <ChannelMembersList thread={thread} names={names} onTogglePause={onTogglePause} busy={busy} />
        </div>
      ) : null}
    </header>
  )
}
