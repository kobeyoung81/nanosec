// The read-only transcript behind a business-unit task's 「过程」 drawer.
//
// It is the chat page's own view of one session, mounted without a composer:
// history comes from the stored session row through the same `messagesFromProvider`
// mapping (so message ids are `hist-<sid>-…` and survive a re-read), live updates
// arrive over the same gateway WebSocket the chat uses, and the same virtualised
// list (`react-virtuoso` + `MessageGroup`) folds each think→tool run the way the
// chat page does. Nothing here sends: the drawer reads.

import './styles.css'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Virtuoso } from 'react-virtuoso'
import type { PageContext } from './contract'
import { setHost } from './host'
import { useAgent, type LoadedSegment } from './agent/hooks/useAgent'
import { readAgentSession } from './agent/lib/api'
import { GATEWAY_URL } from './agent/lib/agentApi'
import { buildTaskSegment } from './agent/lib/taskSegment'
import { BASE_FIRST_ITEM_INDEX, nextFirstItemIndex, sameKeys } from './agent/lib/transcriptIndex'
import { groupMessages, MessageGroup, visibleMessages } from './agent/components/chat/MessageList'

export function TaskProcess({
  ctx,
  sessionId,
  agentId,
  className,
}: {
  ctx: PageContext
  sessionId: string
  agentId?: string
  className?: string
}) {
  setHost(ctx)
  const { t } = useTranslation()

  // The WebSocket needs the agent the session belongs to. The task row knows it
  // (the assignee); when the caller did not pass it, the session record does.
  const [resolvedAgentId, setResolvedAgentId] = useState<string | null>(agentId ?? null)
  useEffect(() => {
    setResolvedAgentId(agentId ?? null)
  }, [agentId, sessionId])
  useEffect(() => {
    if (resolvedAgentId || !sessionId) {
      return
    }
    let alive = true
    readAgentSession(sessionId)
      .then((read) => {
        if (alive && !read.notModified && read.detail.agent_id) {
          setResolvedAgentId(read.detail.agent_id)
        }
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [resolvedAgentId, sessionId])

  const loadSegment = useCallback(async (sid: string, etag?: string): Promise<LoadedSegment> => {
    const read = await readAgentSession(sid, { etag })
    if (read.notModified) {
      return { sessionId: sid, messages: [], previousSessionId: null, turnRunning: false, notModified: true }
    }
    return { ...buildTaskSegment(sid, read.detail), etag: read.etag }
  }, [])

  const chat = useAgent(GATEWAY_URL, ctx.token, resolvedAgentId, sessionId, loadSegment)

  const groups = useMemo(() => groupMessages(visibleMessages(chat.messages)), [chat.messages])
  const keys = useMemo(() => groups.map((group) => group.key), [groups])
  // Older history is prepended to the front of `data`; moving the first virtual
  // index with it is what keeps the reader's place (and every open fold) while
  // the list grows at the top.
  const [indexState, setIndexState] = useState(() => ({ first: BASE_FIRST_ITEM_INDEX, keys }))
  if (!sameKeys(indexState.keys, keys)) {
    setIndexState({ first: nextFirstItemIndex(indexState.first, indexState.keys, keys), keys })
  }

  return (
    <div
      data-task-process=""
      data-turn-running={chat.serverRunning ? '1' : '0'}
      className={className ?? 'flex h-full min-h-0 flex-col'}
    >
      <div className="min-h-0 flex-1">
        {groups.length === 0 ? (
          <div data-task-process-empty="" className="p-3 text-sm text-muted-foreground">
            {t('bu.task.process.empty', { defaultValue: '还没有记录' })}
          </div>
        ) : (
          <div data-transcript="" data-transcript-position="bottom" className="h-full min-h-0">
            <Virtuoso
              data={groups}
              firstItemIndex={indexState.first}
              initialTopMostItemIndex={{ index: 'LAST', align: 'end', offset: 0 }}
              computeItemKey={(_, group) => group.key}
              itemContent={(_, group) => (
                <div className="px-4 pb-4">
                  <MessageGroup group={group} onRetry={() => {}} />
                </div>
              )}
              followOutput={(atBottom) => (atBottom ? 'auto' : false)}
              startReached={() => chat.loadOlder?.()}
              style={{ overflowAnchor: 'none' }}
              className="h-full min-w-0"
            />
          </div>
        )}
      </div>
    </div>
  )
}
