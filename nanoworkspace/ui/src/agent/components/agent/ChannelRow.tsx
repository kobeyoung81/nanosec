// ChannelRow is one channel in the sidebar. It is the same row in the pinned
// section, in the channel list, and inside the DM group: an object moves between
// them, it does not change shape. data-object-kind is what tells the two kinds
// apart in one list.
//
// A direct message is a row with two differences: it carries no pin action (the
// DM group is its only home) and no member count (two agents is not a number
// worth showing). Both are absences, not hidden nodes, so a test can count them.
import { ArrowLeftRight, Hash, Pin as PinIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type { Thread } from '../../lib/threads'

export function ChannelRow({
  thread,
  selected,
  pinned,
  pinnable = true,
  onOpen,
  onTogglePin,
}: {
  thread: Thread
  selected: boolean
  pinned: boolean
  pinnable?: boolean
  onOpen: () => void
  onTogglePin: () => void
}) {
  const { t } = useTranslation()
  const count = thread.members.length
  return (
    <div
      className={
        selected
          ? 'mb-0.5 flex w-full items-center gap-1 rounded-md bg-primary/10 pl-2.5 text-left text-sm text-primary'
          : 'mb-0.5 flex w-full items-center gap-1 rounded-md pl-2.5 text-left text-sm text-muted-foreground hover:bg-accent hover:text-foreground'
      }
      data-channel-row={thread.id}
      data-dm-row={thread.dm ? '' : undefined}
      data-object="channel"
      data-object-kind="channel"
    >
      <button type="button" onClick={onOpen} className="flex min-w-0 flex-1 items-center gap-2 py-1.5 text-left">
        {/* A channel is a room; a direct message is a line between two agents.
            The icon is what tells them apart before the title is read. */}
        {thread.dm ? (
          <ArrowLeftRight className="h-3.5 w-3.5 shrink-0" data-object-dm-icon="" />
        ) : (
          <Hash className="h-3.5 w-3.5 shrink-0" />
        )}
        <span className="min-w-0 flex-1 truncate">{thread.title || t('channel.untitled')}</span>
        {thread.unread && !selected ? (
          <span data-channel-unread="" aria-label={t('channel.unread', { defaultValue: '未读' })} className="size-1.5 shrink-0 rounded-full bg-success" />
        ) : null}
        {thread.dm ? (
          <span
            className="shrink-0 rounded bg-muted px-1 text-[10px] text-muted-foreground"
            data-object-dm=""
          >
            {t('channel.dm', { defaultValue: '私聊' })}
          </span>
        ) : null}
        {thread.dm ? null : (
          <span className="shrink-0 text-[11px] tabular-nums" data-object-count={count}>
            {thread.muted_at ? t('channel.mutedShort') : t('channel.memberCount', { count })}
          </span>
        )}
      </button>
      {pinnable && !thread.dm ? (
        <button
          type="button"
          onClick={onTogglePin}
          aria-pressed={pinned}
          aria-label={pinned ? t('agent.unpin') : t('agent.pin')}
          title={pinned ? t('agent.unpin') : t('agent.pin')}
          className={pinned ? 'flex h-7 w-7 shrink-0 items-center justify-center rounded text-primary' : 'flex h-7 w-7 shrink-0 items-center justify-center rounded text-muted-foreground/60 hover:text-foreground'}
        >
          <PinIcon className="h-3.5 w-3.5" />
        </button>
      ) : null}
    </div>
  )
}
