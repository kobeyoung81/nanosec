import { useState } from 'react'
import type { PanelContext } from '../contract'

type Row = { id: string; seq: number; kind: string; author_name?: string; content: string }

/**
 * The agent's work behind one task: the thinking and tool rows the bus forwards
 * from a `bu` turn. A bu task is never delivered through a conversation, so
 * this thread is the only place its process is kept; the button is shown for
 * every task and answers "no records yet" until the first turn writes one.
 */
export function TaskProcess({ ctx, taskId, workflowId }: { ctx: PanelContext; taskId: string; workflowId?: string }) {
  const [open, setOpen] = useState(false)
  const [rows, setRows] = useState<Row[]>([])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const workflow = workflowId || (taskId.includes(':') ? taskId.slice(0, taskId.indexOf(':')) : taskId)
  const session = `bu:${workflow}:${taskId}`

  const load = async () => {
    setOpen(true)
    setLoading(true)
    setError('')
    try {
      const res = await fetch(
        `/api/v1/workspace/conv/task-process?session_id=${encodeURIComponent(session)}`,
        { headers: ctx.token ? { Authorization: `Bearer ${ctx.token}` } : {} },
      )
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const body = await res.json()
      setRows(Array.isArray(body.messages) ? body.messages : [])
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }

  const kindLabel = (kind: string) => {
    if (kind === 'thought') return ctx.t('bu.task.process.thought', { defaultValue: '思考' })
    if (kind === 'tool_use') return ctx.t('bu.task.process.toolUse', { defaultValue: '工具调用' })
    if (kind === 'tool_result') return ctx.t('bu.task.process.toolResult', { defaultValue: '工具结果' })
    if (kind === 'system') return ctx.t('bu.task.process.system', { defaultValue: '系统' })
    return ctx.t('bu.task.process.answer', { defaultValue: '回复' })
  }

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
            className="flex h-full w-full max-w-xl flex-col bg-background shadow-xl"
            onClick={(event) => event.stopPropagation()}
          >
            <div className="flex items-center justify-between border-b p-3">
              <span className="text-sm font-semibold">
                {ctx.t('bu.task.process.title', { defaultValue: '工作过程（只读）' })}
              </span>
              <button type="button" className="rounded-md border px-2 py-1 text-xs" onClick={() => setOpen(false)}>
                {ctx.t('bu.task.process.close', { defaultValue: '关闭' })}
              </button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto p-3 text-sm">
              {loading && <div className="text-muted-foreground">{ctx.t('bu.console.loading')}</div>}
              {!loading && error && <div className="text-destructive">{error}</div>}
              {!loading && !error && rows.length === 0 && (
                <div className="text-muted-foreground">
                  {ctx.t('bu.task.process.empty', { defaultValue: '还没有记录' })}
                </div>
              )}
              {!loading && rows.map((row) => (
                <div key={row.id} data-process-row={row.kind} className="mb-2 border-b pb-2 last:border-0">
                  <div className="mb-1 text-xs text-muted-foreground">
                    {kindLabel(row.kind)}
                    {row.author_name ? ` · ${row.author_name}` : ''}
                  </div>
                  <pre className="whitespace-pre-wrap break-words font-mono text-xs">{row.content}</pre>
                </div>
              ))}
            </div>
          </aside>
        </div>
      )}
    </>
  )
}
