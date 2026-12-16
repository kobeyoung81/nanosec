import { useState, type ComponentType } from 'react'
import type { PanelContext } from '../contract'

/**
 * The task's 「过程」 drawer: a thin shell around the shell's `TaskProcess` slot.
 *
 * The transcript itself is the workspace module's chat view — the same virtual
 * list, `MessageGroup` folds and WebSocket stream the chat page uses, mounted
 * read-only — borrowed through `ctx.ui.TaskProcess`. This file only owns the
 * button and the drawer frame.
 */
export function TaskProcess({
  ctx,
  taskId,
  workflowId,
  agentId,
}: {
  ctx: PanelContext
  taskId: string
  workflowId?: string
  agentId?: string
}) {
  const [open, setOpen] = useState(false)
  const workflow = workflowId || (taskId.includes(':') ? taskId.slice(0, taskId.indexOf(':')) : taskId)
  const session = `bu:${workflow}:${taskId}`
  const Provided = ctx.ui?.TaskProcess as ComponentType<{ sessionId: string; agentId?: string }> | undefined

  return (
    <>
      <button
        type="button"
        data-task-process-open=""
        className="rounded-md border px-2 py-1 text-xs hover:bg-muted"
        onClick={() => setOpen(true)}
      >
        {ctx.t('bu.task.process.button', { defaultValue: '过程' })}
      </button>
      {open && (
        <div className="fixed inset-0 z-50 flex justify-end bg-black/30" onClick={() => setOpen(false)}>
          <aside
            data-task-process=""
            className="flex h-full w-full max-w-2xl flex-col bg-background shadow-xl"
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
            <div className="min-h-0 flex-1 overflow-hidden">
              {Provided ? (
                <Provided sessionId={session} agentId={agentId} />
              ) : (
                <div data-task-process-unavailable="1" className="p-3 text-sm text-muted-foreground">
                  {ctx.t('bu.task.process.empty', { defaultValue: '还没有记录' })}
                </div>
              )}
            </div>
          </aside>
        </div>
      )}
    </>
  )
}
