import { useState } from 'react'
import type { ApiBatch, ApiTodo } from '../../lib/todoApi'
import { batchActions, batchStateLabelKey } from '../../lib/todoData'

type Props = {
  batches: ApiBatch[]
  schedulable: ApiTodo[]
  canManage: boolean
  busy?: boolean
  onCreate: (name: string) => void
  onAct: (batch: ApiBatch, action: string, input: Record<string, unknown>) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// Batches are a person's cut: only scheduled todos enter, a frozen one cannot be
// edited, and the one start button asks for the run's inputs.
export function TodoBatches({ batches, schedulable, canManage, busy, onCreate, onAct, t }: Props) {
  const [name, setName] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const [workflow, setWorkflow] = useState('')

  return (
    <section className="space-y-3">
      {canManage ? (
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (!name.trim()) return
            onCreate(name.trim())
            setName('')
          }}
        >
          <input
            className="min-w-48 flex-1 rounded border border-border bg-background px-2 py-1.5 text-sm"
            placeholder={t('bu.todo.batch.namePlaceholder')}
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
          <button type="submit" disabled={busy} className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50">
            {t('bu.todo.batch.create')}
          </button>
        </form>
      ) : null}

      {batches.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('bu.todo.batch.empty')}</p>
      ) : (
        <ul className="space-y-2">
          {batches.map((batch) => {
            const actions = batchActions(batch)
            return (
              <li key={batch.id} className="rounded-md border border-border p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">{batch.name}</span>
                  <span className="rounded border border-border px-1 text-xs">{t(batchStateLabelKey(batch.state))}</span>
                  <span className="text-xs text-muted-foreground">
                    {t('bu.todo.batch.members', { count: batch.members?.length ?? 0 })}
                  </span>
                </div>
                <ul className="mt-1 text-sm text-muted-foreground">
                  {(batch.members ?? []).map((member) => (
                    <li key={member.id}>
                      #{member.number} {member.title}
                    </li>
                  ))}
                </ul>
                {batch.instance_id ? (
                  <p className="text-xs text-muted-foreground">{t('bu.todo.batch.instance', { id: batch.instance_id })}</p>
                ) : null}
                {canManage ? (
                  <div className="mt-2 flex flex-wrap gap-2">
                    {actions.includes('add') ? (
                      <details className="w-full">
                        <summary className="cursor-pointer text-sm text-primary">{t('bu.todo.batch.add')}</summary>
                        <ul className="mt-1 space-y-1">
                          {schedulable.length === 0 ? (
                            <li className="text-sm text-muted-foreground">{t('bu.todo.batch.noSchedulable')}</li>
                          ) : (
                            schedulable.map((todo) => (
                              <li key={todo.id}>
                                <label className="flex items-center gap-2 text-sm">
                                  <input
                                    type="checkbox"
                                    checked={selected.includes(todo.id)}
                                    onChange={(event) =>
                                      setSelected((current) =>
                                        event.target.checked ? [...current, todo.id] : current.filter((id) => id !== todo.id),
                                      )
                                    }
                                  />
                                  #{todo.number} {todo.title}
                                </label>
                              </li>
                            ))
                          )}
                        </ul>
                        <button
                          type="button"
                          className="mt-1 rounded border border-border px-2 py-1 text-sm"
                          onClick={() => {
                            onAct(batch, 'add', { member_ids: selected })
                            setSelected([])
                          }}
                        >
                          {t('bu.todo.batch.addSelected')}
                        </button>
                      </details>
                    ) : null}
                    {actions.includes('freeze') ? (
                      <button type="button" className="rounded border border-border px-2 py-1 text-sm" onClick={() => onAct(batch, 'freeze', {})}>
                        {t('bu.todo.batch.freeze')}
                      </button>
                    ) : null}
                    {actions.includes('cancel') ? (
                      <button
                        type="button"
                        className="rounded border border-red-300 px-2 py-1 text-sm text-red-700"
                        onClick={() => {
                          const reason = window.prompt(t('bu.todo.batch.cancelReason')) ?? ''
                          if (reason.trim()) onAct(batch, 'cancel', { reason })
                        }}
                      >
                        {t('bu.todo.batch.cancel')}
                      </button>
                    ) : null}
                    {actions.includes('start') ? (
                      <span className="flex flex-wrap items-center gap-2">
                        <input
                          className="rounded border border-border bg-background px-2 py-1 text-sm"
                          placeholder={t('bu.todo.batch.workflowPlaceholder')}
                          value={workflow}
                          onChange={(event) => setWorkflow(event.target.value)}
                        />
                        <button
                          type="button"
                          className="rounded-md bg-primary px-2 py-1 text-sm text-primary-foreground"
                          onClick={() => onAct(batch, 'start', { workflow_id: workflow })}
                        >
                          {t('bu.todo.batch.start')}
                        </button>
                      </span>
                    ) : null}
                  </div>
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
