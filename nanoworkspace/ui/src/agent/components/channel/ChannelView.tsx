// The channel view: one thread with its people, its agents, its ledger.
//
// It replaces the conversation pane when the address carries ?thread=, because a
// thread is not a conversation with one agent: there is no mode switch, every
// message names its author, and the members are part of the page rather than a
// detail behind a menu.
//
// The body is the chat's own renderer (components/chat/MessageList). What this
// file owns is the three regions design §5 says a channel swaps: the header
// (ChannelHeader), the author line (each message's own name) and the composer
// (a thread post, not a turn).
//
// The ledger is the bus's; this view reads it and posts to it. Polling keeps the
// screen honest until the channel gets its own stream — three seconds is short
// enough that "正在回复" and an arriving answer feel live.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Loader2, Send } from 'lucide-react'
import { Button } from '../ui/button'
import { useWorkbench } from '../../workbench/context'
import { Virtuoso, type VirtuosoHandle } from 'react-virtuoso'
import type { Goal } from '../../lib/goalApi'
import { groupMessages, MessageGroup, visibleMessages, type ChannelAuthor } from '../chat/MessageList'
import { ComposerFrame } from '../chat/ComposerFrame'
import { ChannelHeader } from './ChannelHeader'
import {
  agentMembers,
  getThread,
  applyPending,
  getThreadAfter,
  getThreadBefore,
  markRead,
  postThreadMessage,
  privateThreadsFor,
  setMemberPaused,
  type Thread,
  type ThreadMessage,
} from '../../lib/threads'
import { authorNames, THREAD_POLL_MS, toAgentMessages } from '../../lib/threadSource'
import { BASE_FIRST_ITEM_INDEX } from '../../lib/transcriptIndex'
import { cachedThread, rememberThread } from '../../lib/threadCache'
import { useDocumentVisible } from '../../hooks/useDocumentVisible'
import { roundProgress, roundState } from '../../lib/channelRound'
import { applyMention, mentionOptions, mentionQuery, moveMention } from '../../lib/mention'
import type { AgentMessage } from '../../hooks/useAgent'

/** Merge incremental rows by id, keeping the existing object for rows we already
 *  have: a poll with no new rows must not invalidate memoized rows. */
function mergeMessages(current: ThreadMessage[], incoming: ThreadMessage[]): ThreadMessage[] {
  if (incoming.length === 0) {
    return current
  }
  const byID = new Map(current.map((message) => [message.id, message]))
  for (const message of incoming) {
    byID.set(message.id, message)
  }
  return [...byID.values()].sort((a, b) => a.seq - b.seq)
}

export function ChannelView({ threadId, agentNames }: { threadId: string; agentNames: Map<string, string> }) {
  const { t } = useTranslation()
  const { agents: workspaceAgents, ops } = useWorkbench()
  const [thread, setThread] = useState<Thread | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const [busy, setBusy] = useState(false)
  // @ completion: which word the caret is in, and which row is highlighted.
  const [mention, setMention] = useState<{ query: string; start: number } | null>(null)
  const [mentionIndex, setMentionIndex] = useState(0)
  // The private work threads behind one message (the agent's process, read-only).
  const [privateAnchor, setPrivateAnchor] = useState<string | null>(null)
  const [privateRows, setPrivateRows] = useState<Array<{ agentID: string; rows: ThreadMessage[] }>>([])
  const [privateBusy, setPrivateBusy] = useState(false)
  // The goal this topic claimed (task_ref). It arrives with the open read, so a
  // topic without one costs nothing.
  const task: Goal | null = thread?.task ?? null
  const draftRef = useRef<HTMLTextAreaElement | null>(null)
  const aliveRef = useRef(true)
  // A channel polls only while it is on screen (its dock tab visible and the page
  // visible). The cursor is a ref so a new message does not restart the timer.
  const docVisible = useDocumentVisible()
  const [onScreen, setOnScreen] = useState(true)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [olderExhausted, setOlderExhausted] = useState(false)
  const latestSeqRef = useRef(0)
  const markedRef = useRef(0)
  const transcriptRef = useRef<HTMLDivElement | null>(null)
  const listRef = useRef<VirtuosoHandle | null>(null)
  const openedRef = useRef<string | null>(null)
  const observerRef = useRef<IntersectionObserver | null>(null)

  const applyThread = useCallback((next: Thread) => {
    latestSeqRef.current = next.latestSeq ?? latestSeqRef.current
    setThread(next)
    setError(null)
    rememberThread(next)
  }, [])

  const load = useCallback(() => {
    getThread(threadId)
      .then((next) => {
        if (aliveRef.current) {
          applyThread(next)
        }
      })
      .catch((err: Error) => {
        if (aliveRef.current) {
          setError(err.message)
        }
      })
  }, [threadId, applyThread])

  // Open: paint the cached snapshot first (a revisit is instant), then read the
  // newest page in the background.
  useEffect(() => {
    aliveRef.current = true
    setOlderExhausted(false)
    const cached = cachedThread(threadId)
    if (cached) {
      latestSeqRef.current = cached.latestSeq ?? 0
      setThread(cached)
    } else {
      latestSeqRef.current = 0
      setThread(null)
    }
    load()
    return () => {
      aliveRef.current = false
    }
  }, [threadId, load])

  // Poll only what is new, and only while the pane is on screen. A hidden dock
  // tab and a backgrounded page both stop the timer; returning fires one read.
  const ready = thread !== null
  useEffect(() => {
    if (!ready || !onScreen || !docVisible) {
      return
    }
    let alive = true
    const tick = () => {
      getThreadAfter(threadId, latestSeqRef.current)
        .then(({ messages, latestSeq, pending }) => {
          if (!alive) {
            return
          }
          if (latestSeq && latestSeq > latestSeqRef.current) {
            latestSeqRef.current = latestSeq
          }
          setThread((prev) => {
            if (!prev) {
              return prev
            }
            let rows = prev.messages ?? []
            if (messages.length > 0) {
              rows = mergeMessages(rows, messages)
            }
            rows = applyPending(rows, pending)
            if (rows === prev.messages && latestSeqRef.current === prev.latestSeq) {
              return prev
            }
            const next = { ...prev, messages: rows, latestSeq: latestSeqRef.current }
            rememberThread(next)
            return next
          })
        })
        .catch(() => {
          // keep the rows already on screen; the next tick retries
        })
    }
    const timer = setInterval(tick, THREAD_POLL_MS)
    return () => {
      alive = false
      clearInterval(timer)
    }
  }, [threadId, ready, onScreen, docVisible])

  // Opening a topic and looking at it is what "read" means. The mark is
  // monotonic server-side, so a late report from an older tab cannot un-read it.
  const closed = Boolean(thread && thread.state && thread.state !== 'open')
  useEffect(() => {
    if (!thread || thread.dm || closed || !docVisible || !onScreen) {
      return
    }
    const seq = thread.latestSeq ?? 0
    if (seq <= 0 || seq <= markedRef.current) {
      return
    }
    markedRef.current = seq
    void markRead(thread.id, seq).catch(() => {
      markedRef.current = 0
    })
  }, [thread?.id, thread?.latestSeq, thread?.dm, closed, docVisible, onScreen])

  // The transcript's own visibility: a dock tab in the vault is display:none, so
  // IntersectionObserver reports it as off screen.
  const attachTranscript = useCallback((el: HTMLDivElement | null) => {
    transcriptRef.current = el
    observerRef.current?.disconnect()
    observerRef.current = null
    if (!el) {
      setOnScreen(false)
      return
    }
    const observer = new IntersectionObserver((entries) => {
      setOnScreen(Boolean(entries[0]?.isIntersecting))
    })
    observer.observe(el)
    observerRef.current = observer
  }, [])

  const loadOlder = useCallback(async () => {
    const first = (thread?.messages ?? [])[0]
    if (!first || loadingOlder) {
      return
    }
    setLoadingOlder(true)
    try {
      const page = await getThreadBefore(threadId, first.seq, 50)
      if (page.length < 50) {
        setOlderExhausted(true)
      }
      if (page.length > 0) {
        const current = thread?.messages ?? []
        const merged = mergeMessages(page, current)
        const scroller = transcriptRef.current?.querySelector('[data-virtuoso-scroller]') as HTMLElement | null
        const beforeTop = scroller?.scrollTop ?? 0
        const beforeHeight = scroller?.scrollHeight ?? 0
        setThread((prev) => {
          if (!prev) {
            return prev
          }
          const next = { ...prev, messages: merged }
          rememberThread(next)
          return next
        })
        // The rows above the reader grew by exactly the height the list gained;
        // adding that difference back to scrollTop keeps the reader's row still.
        const restore = () => {
          const el = transcriptRef.current?.querySelector('[data-virtuoso-scroller]') as HTMLElement | null
          if (el) {
            el.scrollTop = beforeTop + (el.scrollHeight - beforeHeight)
          }
        }
        window.requestAnimationFrame(() => window.requestAnimationFrame(restore))
        window.setTimeout(restore, 120)
      }
    } catch {
      // keep what is on screen
    } finally {
      setLoadingOlder(false)
    }
  }, [thread, threadId, loadingOlder])

  // The round, not the raw delivery list: a member that answered or chose silence
  // has ended its turn, and only the remainder is still a placeholder (界面 §5 图 5-1).
  const round = useMemo(() => roundState(thread), [thread])
  const pending = round.pending
  const progress = roundProgress(round)
  const agents = useMemo(() => agentMembers(thread), [thread])
  const nameOf = (id: string) => agentNames.get(id) ?? id
  const options = mention ? mentionOptions(thread?.members ?? [], nameOf, mention.query) : []
  const open = mention !== null && options.length > 0

  const choose = (index: number) => {
    if (!mention) return
    const option = options[index]
    if (!option) return
    const caret = draftRef.current?.selectionStart ?? draft.length
    const next = applyMention(draft, mention.start, caret, option.label)
    setDraft(next.text)
    setMention(null)
    setMentionIndex(0)
    // The caret lands after the inserted name; the field owns the position.
    requestAnimationFrame(() => {
      const el = draftRef.current
      if (!el) return
      el.focus()
      el.setSelectionRange(next.caret, next.caret)
    })
  }

  // Each row's author comes from the row itself: one channel has many speakers,
  // so a single name per group would be wrong for every row but one.
  const rows = useMemo(() => {
    const messages = thread?.messages ?? []
    const names = authorNames(messages, nameOf, {
      system: t('channel.system'),
      you: t('channel.you'),
    })
    const ledger = new Map<string, ThreadMessage>(messages.map((message) => [message.id, message]))
    // 界面 §6: every row carries a name, a role badge and a time. The role is the
    // agent's mode, which lives on the agent row, not on the ledger.
    const byID = new Map(workspaceAgents.map((agent) => [agent.id, agent]))
    const authors = new Map<string, ChannelAuthor>()
    for (const message of messages) {
      const agentRow = message.author_kind === 'agent' ? byID.get(message.author_id) : undefined
      authors.set(message.id, {
        id: message.author_id,
        name: names.get(message.id) ?? message.author_id,
        role: message.author_kind === 'agent' ? (agentRow?.type_id ?? 'build') : undefined,
        at: message.created_at,
        avatar: agentRow?.avatar,
      })
    }
    return {
      groups: groupMessages(visibleMessages(toAgentMessages(messages))),
      authorOf: (m: AgentMessage) => authors.get(m.id),
      owes: (id: string) => ledger.get(id)?.unanswered ?? [],
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [thread, agentNames, t, workspaceAgents])

  // Virtuoso takes components, not children: the "load older" affordance is its
  // header and the replying placeholders are its footer.
  const transcriptHeader = useMemo(
    () =>
      function TranscriptHeader() {
        if (!thread?.messages || (thread.messages[0]?.seq ?? 1) <= 1 || olderExhausted) {
          return <div />
        }
        return (
          <div className="px-3 pb-2 text-center">
            <button
              type="button"
              data-load-older=""
              onClick={() => void loadOlder()}
              disabled={loadingOlder}
              className="rounded px-2 py-1 text-[11px] text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-50"
            >
              {loadingOlder ? t('common.loading') : t('channel.loadOlder', { defaultValue: '加载更早' })}
            </button>
          </div>
        )
      },
    [thread?.messages, olderExhausted, loadingOlder, loadOlder, t],
  )

  const transcriptFooter = useMemo(
    () =>
      function TranscriptFooter() {
        if (pending.length === 0) {
          return <div />
        }
        return (
          <div className="px-1 pb-2">
            {pending.map((agentID) => (
              <div
                key={agentID}
                className="mb-2 flex items-center gap-2 px-3 text-xs text-muted-foreground"
                data-replying=""
                data-channel-member-status={agentID}
              >
                <Loader2 className="h-3 w-3 animate-spin" />
                {t('channel.replying', { name: nameOf(agentID) })}
              </div>
            ))}
          </div>
        )
      },
    [pending, agentNames, t],
  )

  // Open on the newest message, once per topic. scrollToIndex takes an offset in
  // the data array; doing it once avoids re-applying an "initial" index on every
  // prepend (which would throw the reader back to the bottom).
  useEffect(() => {
    if (!thread?.id || rows.groups.length === 0 || openedRef.current === thread.id) {
      return
    }
    openedRef.current = thread.id
    const go = () => listRef.current?.scrollToIndex({ index: rows.groups.length - 1, align: 'end', behavior: 'auto' })
    const first = window.requestAnimationFrame(() => window.requestAnimationFrame(go))
    const retry = window.setTimeout(go, 120)
    return () => {
      window.cancelAnimationFrame(first)
      window.clearTimeout(retry)
    }
  }, [thread?.id, rows.groups.length])

  const send = async () => {
    const content = draft.trim()
    if (!content || sending || closed) {
      return
    }
    setSending(true)
    try {
      await postThreadMessage(threadId, content)
      setDraft('')
      load()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setSending(false)
    }
  }

  // The composer's keyboard: the popover takes the arrows and Enter while it is
  // open; otherwise Enter sends and Shift+Enter breaks the line.
  const handleComposerKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (open) {
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        setMentionIndex((i) => moveMention(i, 1, options.length))
        return
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        setMentionIndex((i) => moveMention(i, -1, options.length))
        return
      }
      if (event.key === 'Enter' || event.key === 'Tab') {
        event.preventDefault()
        choose(mentionIndex)
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        setMention(null)
        return
      }
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault()
      void send()
    }
  }

  const openPrivate = async (anchorID: string) => {
    setPrivateAnchor(anchorID)
    setPrivateBusy(true)
    try {
      setPrivateRows(await privateThreadsFor(threadId, anchorID, agents.map((a) => a.id)))
    } finally {
      setPrivateBusy(false)
    }
  }

  // Pausing one member is the roster's only write. The round state comes back
  // with the refetch, so the drawer reflects it without its own polling.
  const togglePause = async (agentID: string, paused: boolean) => {
    if (busy) {
      return
    }
    setBusy(true)
    try {
      await setMemberPaused(threadId, agentID, paused)
      load()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  if (error && !thread) {
    return <p className="p-4 text-sm text-destructive">{error}</p>
  }
  if (!thread) {
    return (
      <div className="flex h-full items-center justify-center">
        <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
      </div>
    )
  }

  return (
    <div className="relative flex h-full min-h-0 flex-col" data-channel={thread.id}>
      <ChannelHeader
        thread={thread}
        pending={pending.length}
        progress={{ done: progress.done, total: progress.total }}
        warn={round.unanswered.length > 0}
        busy={busy}
        names={agentNames}
        onTogglePause={(agentID, paused) => void togglePause(agentID, paused)}
        channelID={thread.channelID}
        currentTopicID={thread.id}
        task={task}
        hasProcess={Boolean(round.messageID)}
        onOpenTask={() => ops.openPanel('tasks')}
        onOpenProcess={() => {
          if (round.messageID) {
            void openPrivate(round.messageID)
          }
        }}
      />

      <div ref={attachTranscript} className="relative min-h-0 flex-1" data-transcript="">
        {rows.groups.length === 0 ? (
          <p className="py-8 text-center text-sm text-muted-foreground">{t('channel.empty')}</p>
        ) : (
          <Virtuoso
            // Keyed by topic so switching topics starts a fresh list (and the
            // effect above scrolls it to the newest row).
            key={thread.id}
            ref={listRef}
            data={rows.groups}
            firstItemIndex={BASE_FIRST_ITEM_INDEX}
            computeItemKey={(_, group) => group.key}
            itemContent={(_, group) => {
              const id = group.message?.id ?? group.key
              const owes = group.message ? rows.owes(group.message.id) : []
              return (
                <div className="px-3 pb-3" data-message-row={group.key} data-message={id}>
                  <MessageGroup group={group} onRetry={() => {}} variant="channel" authorOf={rows.authorOf} />
                  {(thread?.messages ?? []).some((m) => m.id === id && m.author_kind === 'user') && agents.length > 0 ? (
                    <button
                      type="button"
                      data-private-open={id}
                      onClick={() => void openPrivate(id)}
                      className="mt-1 text-[11px] text-muted-foreground hover:text-foreground"
                    >
                      {t('channel.privateThread', { defaultValue: '查看过程' })}
                    </button>
                  ) : null}
                  {owes.length > 0 ? (
                    <p className="mt-1 text-xs text-amber-600" data-unanswered={id}>
                      {t('channel.unanswered', { names: owes.map(nameOf).join(t('channel.listSeparator')) })}
                    </p>
                  ) : null}
                </div>
              )
            }}
            components={{ Header: transcriptHeader, Footer: transcriptFooter }}
            startReached={() => void loadOlder()}
            followOutput={(atBottom) => (atBottom ? 'auto' : false)}
            style={{ height: '100%', overflowAnchor: 'none' }}
            className="px-1 py-3"
          />
        )}
      </div>

      {/* An agent-to-agent direct message is the agents' own conversation: the
          owner reads it, and a composer here would post into a room they are not
          a member of (the message would reach both agents). */}
      {thread.dm ? (
        <div
          className="shrink-0 border-t px-3 py-2 text-xs text-muted-foreground"
          data-dm-readonly=""
        >
          {t('channel.dmReadOnly', { defaultValue: '两个智能体之间的私聊，只能旁读。' })}
        </div>
      ) : closed ? (
        <div className="shrink-0 border-t px-3 py-2 text-xs text-muted-foreground" data-closed-note="">
          {t('channel.closedNote', {
            defaultValue: '这个话题已关闭，不再接收新消息；在「话题」里新建一个继续。',
          })}
        </div>
      ) : (
        <div className="shrink-0 border-t p-2">
          <ComposerFrame
            value={draft}
            onChange={(value, caret) => {
              setDraft(value)
              setMention(mentionQuery(value, caret))
              setMentionIndex(0)
            }}
            onKeyDown={handleComposerKeyDown}
            placeholder={t('channel.composer')}
            above={
              open ? (
                <ul
                  data-mention-menu=""
                  className="absolute bottom-full left-2 z-30 mb-1 w-56 overflow-hidden rounded-md border bg-popover py-1 text-sm shadow-md"
                >
                  {options.map((option, index) => (
                    <li key={option.id}>
                      <button
                        type="button"
                        data-mention-option={option.id}
                        aria-selected={index === mentionIndex}
                        onMouseDown={(event) => {
                          event.preventDefault()
                          choose(index)
                        }}
                        className={
                          index === mentionIndex
                            ? 'flex w-full items-center gap-2 bg-accent px-2 py-1 text-left'
                            : 'flex w-full items-center gap-2 px-2 py-1 text-left hover:bg-accent'
                        }
                      >
                        <span className="truncate">{option.label}</span>
                      </button>
                    </li>
                  ))}
                </ul>
              ) : null
            }
            toolbar={
              <>
                <span
                  data-deliver-hint=""
                  className="min-w-0 flex-1 truncate px-2 text-[11px] text-muted-foreground"
                >
                  {t('channel.deliver', {
                    defaultValue: '将投递给 {{count}} 个智能体',
                    count: agents.length,
                  })}
                </span>
                <Button
                  size="sm"
                  className="mr-1 h-8 shrink-0 gap-1.5"
                  onClick={() => void send()}
                  disabled={sending || !draft.trim()}
                >
                  <Send className="h-3.5 w-3.5" />
                  {t('channel.send')}
                </Button>
              </>
            }
          />
        </div>
      )}

      {agents.length === 0 ? (
        <p className="px-3 pb-2 text-xs text-muted-foreground">{t('channel.noAgents')}</p>
      ) : null}

      {privateAnchor ? (
        <div
          data-private-thread={privateAnchor}
          className="absolute inset-y-0 right-0 z-30 flex w-80 max-w-[calc(100vw-2rem)] flex-col overflow-y-auto border-l bg-card p-2 text-xs shadow-md"
        >
          <div className="mb-1 flex items-center gap-2">
            <span className="font-medium">{t('channel.privateThreadTitle', { defaultValue: '工作过程（只读）' })}</span>
            <button
              type="button"
              data-private-close=""
              onClick={() => setPrivateAnchor(null)}
              className="ml-auto rounded px-1.5 text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              {t('channel.privateThreadClose', { defaultValue: '关闭' })}
            </button>
          </div>
          {privateBusy ? <p className="text-muted-foreground">{t('common.loading')}</p> : null}
          {privateRows.map((group) => (
            <section key={group.agentID} className="mb-2">
              <p className="font-medium text-muted-foreground">{nameOf(group.agentID)}</p>
              {group.rows.length === 0 ? (
                <p className="text-muted-foreground">{t('channel.privateThreadEmpty', { defaultValue: '没有记录' })}</p>
              ) : (
                <ul className="space-y-0.5">
                  {group.rows.slice(0, 60).map((row) => (
                    <li key={row.id} data-private-row={row.id} className="text-muted-foreground" title={row.content}>
                      {row.kind && row.kind !== 'post' ? (
                        <span className="mr-1 text-[10px] uppercase tracking-wide text-muted-foreground/70">
                          {row.kind}
                        </span>
                      ) : null}
                      <span className="whitespace-pre-wrap break-words">{row.content.slice(0, 400)}</span>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          ))}
        </div>
      ) : null}
    </div>
  )
}
