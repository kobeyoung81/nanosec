import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import type { PanelContext } from '../contract'
import {
  formatToolArgs,
  groupTaskMessages,
  messagesFromProvider,
  parseProviderMessages,
  runSummary,
  type TaskGroup,
  type TaskMessage,
  type TaskTool,
} from '../lib/sessionMessages'
import { readTaskSession, readTaskSessionMeta } from '../lib/sessionApi'

/**
 * The agent's work behind one task, read from the task session's persisted
 * provider messages (the same structured transcript the workspace chat renders):
 * consecutive thought/tool rows fold into one bubble that expands into the full
 * chain, the newest page is loaded first, earlier pages come in through "load
 * earlier", and the drawer polls the session's metadata while it is open so new
 * messages appear without reopening.
 */
export function TaskProcess({ ctx, taskId, workflowId }: { ctx: PanelContext; taskId: string; workflowId?: string }) {
  const [open, setOpen] = useState(false)
  const [messages, setMessages] = useState<TaskMessage[]>([])
  const [hasMore, setHasMore] = useState(false)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)

  const workflow = workflowId || (taskId.includes(':') ? taskId.slice(0, taskId.indexOf(':')) : taskId)
  const session = `bu:${workflow}:${taskId}`

  // The `before` index of the oldest page on screen: the next earlier page ends
  // right before it.
  const beforeRef = useRef<number>(0)
  const sigRef = useRef<number | string | undefined>(undefined)

  const applyLatest = useCallback((blob: {
    messages?: string
    total?: number
    before?: number
    has_more?: boolean
    message_count?: number
    turn_running?: boolean
    updated_at?: string
  }) => {
    const base = blob.before ?? 0
    const page = messagesFromProvider(parseProviderMessages(blob.messages ?? '[]'), `task-${base}`)
    setMessages(page)
    setHasMore(Boolean(blob.has_more))
    setRunning(Boolean(blob.turn_running))
    beforeRef.current = base
    sigRef.current = blob.total ?? blob.message_count ?? blob.updated_at ?? page.length
    setError('')
  }, [])

  const loadLatest = useCallback(async () => {
    try {
      const read = await readTaskSession(session, { token: ctx.token, limit: 100 })
      if (read.notModified) return
      applyLatest(read.detail)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [applyLatest, ctx.token, session])

  const load = useCallback(async () => {
    setOpen(true)
    setLoading(true)
    setError('')
    await loadLatest()
  }, [loadLatest])

  const loadEarlier = async () => {
    const before = beforeRef.current
    if (before <= 0) return
    setLoadingMore(true)
    try {
      const read = await readTaskSession(session, { token: ctx.token, limit: 100, before })
      if (read.notModified) return
      const blob = read.detail
      const page = messagesFromProvider(parseProviderMessages(blob.messages ?? '[]'), `task-${before}`)
      setMessages((prev) => [...page, ...prev])
      setHasMore(Boolean(blob.has_more))
      beforeRef.current = blob.before ?? 0
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoadingMore(false)
    }
  }

  // While the drawer is open, poll the session's metadata; reload the newest
  // page when the stored message count changes, or when a turn is running (the
  // thinking rows are appended live). A hidden tab skips the poll.
  useEffect(() => {
    if (!open) return
    const tick = async () => {
      if (document.hidden) return
      try {
        const read = await readTaskSessionMeta(session, { token: ctx.token })
        if (read.notModified) return
        const sig = read.detail.total ?? read.detail.message_count ?? read.detail.updated_at
        const runningNow = Boolean(read.detail.turn_running)
        setRunning(runningNow)
        if (sig !== sigRef.current || runningNow) {
          await loadLatest()
        }
      } catch {
        // The next tick retries; the current content stays on screen.
      }
    }
    const id = window.setInterval(tick, 4000)
    return () => window.clearInterval(id)
  }, [open, session, ctx.token, loadLatest])

  const renderMessage = (m: TaskMessage): ReactNode => {
    switch (m.role) {
      case 'user':
        return (
          <div key={m.id} data-process-row="user" className="mb-2 border-b pb-2 last:border-0">
            <div className="mb-1 text-xs text-muted-foreground">{ctx.t('bu.task.process.user', { defaultValue: '用户' })}</div>
            <pre className="whitespace-pre-wrap break-words font-mono text-xs">{m.content}</pre>
          </div>
        )
      case 'assistant':
        if (m.kind === 'thought') {
          return <ThoughtBlock key={m.id} ctx={ctx} message={m} />
        }
        if (m.kind === 'tool_group') {
          return <ToolGroupBlock key={m.id} ctx={ctx} tools={m.tools} />
        }
        if (m.kind === 'error') {
          return (
            <div key={m.id} data-process-row="system" className="mb-2 border-b pb-2 last:border-0">
              <div className="mb-1 text-xs text-muted-foreground">{ctx.t('bu.task.process.system', { defaultValue: '系统' })}</div>
              <pre className="whitespace-pre-wrap break-words font-mono text-xs text-destructive">
                {m.category}
                {m.detail ? `\n${m.detail}` : ''}
              </pre>
            </div>
          )
        }
        if (m.kind === 'compaction') {
          return (
            <div key={m.id} data-process-row="system" className="mb-2 border-b pb-2 last:border-0">
              <div className="mb-1 text-xs text-muted-foreground">
                {ctx.t('bu.task.process.compaction', { defaultValue: '上下文压缩' })}
              </div>
              <pre className="whitespace-pre-wrap break-words font-mono text-xs">{m.summary}</pre>
            </div>
          )
        }
        return (
          <div key={m.id} data-process-row="post" className="mb-2 border-b pb-2 last:border-0">
            <div className="mb-1 text-xs text-muted-foreground">{ctx.t('bu.task.process.answer', { defaultValue: '回复' })}</div>
            <pre className="whitespace-pre-wrap break-words text-xs">{m.content}</pre>
          </div>
        )
    }
  }

  const renderGroups = (groups: TaskGroup[]) =>
    groups.map((g) =>
      g.run ? (
        <RunBlock key={g.key} ctx={ctx} run={g.run} renderMessage={renderMessage} />
      ) : g.message ? (
        renderMessage(g.message)
      ) : null,
    )

  const grouped = groupTaskMessages(messages)

  return (
    <>
      <button
        type="button"
        data-task-process-open=""
        className="rounded-md border px-2 py-1 text-xs hover:bg-muted"
        onClick={load}
      >
        {ctx.t('bu.task.process.button', { defaultValue: '过程' })}
      </button>
      {open && (
        <div className="fixed inset-0 z-50 flex justify-end bg-black/30" onClick={() => setOpen(false)}>
          <aside
            data-task-process=""
            data-turn-running={running ? '1' : '0'}
            className="flex h-full w-full max-w-xl flex-col bg-background shadow-xl"
            onClick={(event) => event.stopPropagation()}
          >
            <div className="flex items-center justify-between border-b p-3">
              <span className="flex items-center gap-2 text-sm font-semibold">
                {ctx.t('bu.task.process.title', { defaultValue: '工作过程（只读）' })}
                {running && (
                  <span className="text-xs font-normal text-muted-foreground">
                    {ctx.t('bu.task.process.running', { defaultValue: '运行中' })}
                  </span>
                )}
              </span>
              <button type="button" className="rounded-md border px-2 py-1 text-xs" onClick={() => setOpen(false)}>
                {ctx.t('bu.task.process.close', { defaultValue: '关闭' })}
              </button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto p-3 text-sm">
              {hasMore && !loading && (
                <div className="mb-2 flex justify-center">
                  <button
                    type="button"
                    data-task-process-earlier=""
                    disabled={loadingMore}
                    className="rounded-md border px-2 py-1 text-xs"
                    onClick={loadEarlier}
                  >
                    {loadingMore
                      ? ctx.t('bu.console.loading')
                      : ctx.t('bu.task.process.loadEarlier', { defaultValue: '加载更早' })}
                  </button>
                </div>
              )}
              {loading && <div className="text-muted-foreground">{ctx.t('bu.console.loading')}</div>}
              {!loading && error && <div className="text-destructive">{error}</div>}
              {!loading && !error && messages.length === 0 && (
                <div className="text-muted-foreground">
                  {ctx.t('bu.task.process.empty', { defaultValue: '还没有记录' })}
                </div>
              )}
              {!loading && renderGroups(grouped)}
            </div>
          </aside>
        </div>
      )}
    </>
  )
}

// RunBlock collapses a maximal run of thought + tool calls into one bubble: the
// read-only process view is long, and the think→tool chain is what a reader
// skips past. Expanding it shows the rows in order.
function RunBlock({
  ctx,
  run,
  renderMessage,
}: {
  ctx: PanelContext
  run: TaskMessage[]
  renderMessage: (m: TaskMessage) => ReactNode
}) {
  const [expanded, setExpanded] = useState(false)
  const { elapsedMs, thoughtCount, toolCount } = runSummary(run)
  const parts: string[] = []
  if (thoughtCount > 0) {
    parts.push(
      ctx.t('bu.task.process.thoughtFor', {
        defaultValue: '思考 {{duration}} 秒',
        duration: (elapsedMs / 1000).toFixed(1),
      }),
    )
  }
  if (toolCount > 0) parts.push(`${toolCount} ${ctx.t('bu.task.process.toolsUsed', { defaultValue: '个工具' })}`)
  const label = parts.join(' · ') || ctx.t('bu.task.process.thought', { defaultValue: '思考' })

  return (
    <div className="mb-2 border-b pb-2 last:border-0" data-process-row="run">
      <button
        type="button"
        data-task-process-expand=""
        className="flex w-full items-center gap-1.5 rounded-md px-1 py-1 text-left text-xs text-muted-foreground hover:bg-muted"
        onClick={() => setExpanded((v) => !v)}
      >
        <span className="text-[10px]">{expanded ? '▾' : '▸'}</span>
        <span className="font-medium">{label}</span>
      </button>
      {expanded ? <div className="mt-1 pl-2">{run.map((m) => renderMessage(m))}</div> : null}
    </div>
  )
}

function ThoughtBlock({ ctx, message }: { ctx: PanelContext; message: Extract<TaskMessage, { kind: 'thought' }> }) {
  const [expanded, setExpanded] = useState(false)
  const duration = message.elapsedMs != null ? (message.elapsedMs / 1000).toFixed(1) : null
  const label = duration
    ? ctx.t('bu.task.process.thoughtFor', { defaultValue: '思考 {{duration}} 秒', duration })
    : ctx.t('bu.task.process.thought', { defaultValue: '思考' })
  return (
    <div className="mb-2 border-b pb-2 last:border-0" data-process-row="thought">
      <button type="button" className="flex w-full items-center gap-1.5 text-left text-xs text-muted-foreground" onClick={() => setExpanded((v) => !v)}>
        <span className="text-[10px]">{expanded ? '▾' : '▸'}</span>
        <span className="font-medium">{label}</span>
      </button>
      {expanded ? (
        <pre className="mt-1 whitespace-pre-wrap break-words font-mono text-xs text-muted-foreground">{message.content}</pre>
      ) : null}
    </div>
  )
}

function ToolGroupBlock({ ctx, tools }: { ctx: PanelContext; tools: TaskTool[] }) {
  const [expanded, setExpanded] = useState(false)
  const count = tools.length
  return (
    <div className="mb-2 border-b pb-2 last:border-0" data-process-row="tool_group">
      <button type="button" className="flex w-full items-center gap-1.5 text-left text-xs text-muted-foreground" onClick={() => setExpanded((v) => !v)}>
        <span className="text-[10px]">{expanded ? '▾' : '▸'}</span>
        <span className="font-medium">
          {count} {ctx.t('bu.task.process.toolsUsed', { defaultValue: '个工具' })}
        </span>
      </button>
      {expanded ? (
        <ul className="mt-1 divide-y divide-border border-t">
          {tools.map((tool, index) => (
            <li key={tool.id || index} className="min-w-0 py-2">
              <div className="text-xs font-medium">{tool.name}</div>
              {tool.args ? (
                <pre className="mt-1 whitespace-pre-wrap break-words font-mono text-[11px] text-muted-foreground">
                  {formatToolArgs(tool.args)}
                </pre>
              ) : null}
              {tool.result ? (
                <pre className="mt-1 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-md border bg-muted/40 p-2 font-mono text-[11px] text-muted-foreground">
                  {tool.result}
                </pre>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}
