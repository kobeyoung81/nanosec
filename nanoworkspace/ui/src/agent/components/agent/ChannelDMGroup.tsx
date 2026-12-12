// The DM group is one row in the channel list that opens into the direct
// messages. It is folded on first sight and stays folded when the panel comes
// back: a person who wants their DMs reads them here, and a person who does not
// is not made to scroll past them.
//
// The group is a button, so the keyboard contract comes from the element itself.
// It shows the group's name only — no count and no unread marker — because a
// folded row that reports a number invites reading it as one more conversation.
import { useId } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type { Thread } from '../../lib/threads'
import { ChannelRow } from './ChannelRow'

export function ChannelDMGroup({
  rows,
  selectedId,
  expanded,
  onToggle,
  onOpen,
}: {
  rows: Thread[]
  selectedId: string
  expanded: boolean
  onToggle: () => void
  onOpen: (thread: Thread) => void
}) {
  const { t } = useTranslation()
  const panelId = useId()
  if (rows.length === 0) {
    return null
  }
  return (
    <div data-object-dm-section="">
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={expanded}
        aria-controls={panelId}
        data-object-dm-group=""
        className="mb-0.5 flex w-full items-center gap-2 rounded-md py-1.5 pl-2.5 text-left text-sm text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:ring-1 focus-visible:ring-ring focus-visible:outline-none"
      >
        {expanded ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0" aria-hidden />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden />
        )}
        <span className="truncate">{t('channel.dm', { defaultValue: '私聊' })}</span>
      </button>
      <div id={panelId} hidden={!expanded}>
        {expanded
          ? rows.map((thread) => (
              <ChannelRow
                key={thread.id}
                thread={thread}
                selected={thread.id === selectedId}
                pinned={false}
                pinnable={false}
                onOpen={() => onOpen(thread)}
                onTogglePin={() => undefined}
              />
            ))
          : null}
      </div>
    </div>
  )
}
