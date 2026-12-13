import { useState } from 'react'
import type { ApiBatch, ApiChange, ApiTodo } from '../../lib/todoApi'
import { statusLabelKey } from '../../lib/todoStatus'
import { batchName, deliverBlocked, formatWhen, priorityLabel, todoRef } from '../../lib/todoData'
import { TodoActionBar } from './TodoActionBar'
import { TransferDialog, needsForm } from './TransferDialog'
import { EvidenceList } from './EvidenceList'
import { canEdit } from '../../lib/todoEvidence'
import { DeliverDialog } from './DeliverDialog'

type Props = {
  todo: ApiTodo
  changes: ApiChange[]
  busy?: boolean
  onClose: () => void
  onAct: (action: string, input: Record<string, unknown>) => void
  onEdit: (patch: Record<string, unknown>) => void
  onDelete: () => void
  // The shared detail renders "initiate delivery" wherever it is opened: the
  // management page and the workbench partition both use this one component
  // (FR-23, AC-48).
  batches?: ApiBatch[]
  deliverCandidates?: ApiTodo[]
  onDeliver?: (name: string, memberIds: string[]) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

function Field({ label, value }: { label: string; value?: string }) {
  if (!value) return null
  return (
    <div className="text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="whitespace-pre-wrap break-words">{value}</dd>
    </div>
  )
}

export function TodoDetail({ todo, changes, busy, onClose, onAct, onEdit, onDelete, batches, deliverCandidates, onDeliver, t }: Props) {
  const [asking, setAsking] = useState<string | null>(null)
  const [editing, setEditing] = useState(false)
  const [delivering, setDelivering] = useState(false)
  const [title, setTitle] = useState(todo.title)
  const [problem, setProblem] = useState(todo.problem)
  const [details, setDetails] = useState(todo.details ?? '')
  const [priority, setPriority] = useState(todo.priority ?? '')
  const blocked = deliverBlocked(todo)
  const batchLabel = todo.batch_id ? batchName(batches, todo.batch_id, t) : ''
  const canDeliver = Boolean(onDeliver) && todo.role === 'owner'
  const blockText = blocked === 'batch'
    ? t('bu.todo.deliver.blocked.batch', { name: batchLabel })
    : blocked ? t(`bu.todo.deliver.blocked.${blocked}`) : ''

  const handleAction = (action: string) => {
    if (needsForm(action)) {
      setAsking(action)
      return
    }
    if ((action === 'decline' || action === 'archive') && !window.confirm(t(`bu.todo.action.confirm.${action}`))) {
      return
    }
    onAct(action, {})
  }

  return (
    <aside aria-label={t('bu.todo.detail.label')} className="space-y-4 rounded-md border border-border p-4">
      <header className="flex items-start justify-between gap-2">
        <div>
          <p className="text-xs text-muted-foreground">{todoRef(todo)}</p>
          <h2 className="text-lg font-semibold">{todo.title}</h2>
          <p className="text-sm text-muted-foreground">
            {t(statusLabelKey(todo.status))} · {t(`bu.todo.role.${todo.role}`)}
          </p>
        </div>
        <button type="button" onClick={onClose} className="rounded border border-border px-2 py-1 text-sm">
          {t('bu.todo.detail.close')}
        </button>
      </header>

      <dl className="grid gap-2 sm:grid-cols-2">
        <Field label={t('bu.todo.field.problem')} value={todo.problem} />
        <Field label={t('bu.todo.field.type')} value={todo.type} />
        <Field label={t('bu.todo.field.source')} value={todo.source} />
        <Field label={t('bu.todo.field.assignee')} value={todo.assignee} />
        <Field label={t('bu.todo.field.priority')} value={priorityLabel(t, todo.priority)} />
        {todo.batch_id ? <Field label={t('bu.todo.field.batch')} value={batchLabel || todo.batch_id} /> : null}
        <Field label={t('bu.todo.field.details')} value={todo.details} />
        <Field label={t('bu.todo.field.created')} value={formatWhen(todo.created_at)} />
        <Field label={t('bu.todo.field.updated')} value={formatWhen(todo.updated_at)} />
        {todo.deferral ? <Field label={t('bu.todo.field.deferReason')} value={todo.deferral.reason} /> : null}
        {todo.deferral ? <Field label={t('bu.todo.field.reviewCondition')} value={todo.deferral.review_condition} /> : null}
        {todo.decline ? <Field label={t('bu.todo.field.declineReason')} value={todo.decline.reason} /> : null}
        {todo.origin ? (
          <Field
            label={t('bu.todo.field.origin')}
            value={`${todo.origin.org_id}/${todo.origin.bu_id} #${todo.origin.number}`}
          />
        ) : null}
        {todo.transfer && todo.transfer.state === 'pending' ? (
          <Field
            label={t('bu.todo.field.transferTo')}
            value={`${todo.transfer.target_org}/${todo.transfer.target_bu}`}
          />
        ) : null}
        {todo.merged_into ? (
          <Field label={t('bu.todo.field.mergedInto')} value={`#${todo.merged_into.number}`} />
        ) : null}
        {todo.delivery ? <Field label={t('bu.todo.field.instance')} value={todo.delivery.instance_id} /> : null}
      </dl>

      {todo.merged_from && todo.merged_from.length > 0 ? (
        <section>
          <h3 className="text-sm font-medium">{t('bu.todo.field.mergedFrom')}</h3>
          <ul className="text-sm">
            {todo.merged_from.map((source) => (
              <li key={source.id}>
                #{source.number} {source.title}
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {todo.suggestions && todo.suggestions.length > 0 ? (
        <section>
          <h3 className="text-sm font-medium">{t('bu.todo.field.suggestions')}</h3>
          <ul className="space-y-2">
            {todo.suggestions.map((suggestion) => (
              <li key={suggestion.seq} className="rounded border border-border p-2 text-sm">
                <p>
                  #{suggestion.seq} {suggestion.by}
                  {suggestion.adopted ? ` · ${t('bu.todo.suggestion.adopted')}` : ''}
                </p>
                <p className="text-muted-foreground">{suggestion.rationale}</p>
                <EvidenceList evidence={suggestion.evidence ?? []} t={t} />
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {asking ? (
        <TransferDialog
          todo={todo}
          busy={busy}
          onCancel={() => setAsking(null)}
          onSubmit={(action, input) => {
            setAsking(null)
            onAct(action, input)
          }}
          t={t}
        />
      ) : (
        <TodoActionBar allowed={todo.allowed_actions} busy={busy} onAction={handleAction} t={t} />
      )}

      {canDeliver ? (
        <section className="space-y-2">
          <button
            type="button"
            data-deliver=""
            disabled={Boolean(blocked) || busy}
            title={blockText || undefined}
            onClick={() => setDelivering(true)}
            className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50"
          >
            {t('bu.todo.action.deliver')}
          </button>
          {blocked ? <p className="text-xs text-muted-foreground">{blockText}</p> : null}
          {delivering && !blocked ? (
            <DeliverDialog
              todo={todo}
              candidates={deliverCandidates ?? []}
              busy={busy}
              onCancel={() => setDelivering(false)}
              onSubmit={(name, memberIds) => {
                setDelivering(false)
                onDeliver?.(name, memberIds)
              }}
              t={t}
            />
          ) : null}
        </section>
      ) : null}

      <section className="flex flex-wrap gap-2">
        {canEdit(todo) ? (
          <button type="button" className="rounded border border-border px-2 py-1 text-sm" onClick={() => setEditing(!editing)}>
            {t('bu.todo.action.edit')}
          </button>
        ) : null}
        {todo.role === 'owner' ? (
          <button
            type="button"
            className="rounded border border-red-300 px-2 py-1 text-sm text-red-700"
            onClick={() => {
              if (window.confirm(t('bu.todo.action.confirm.delete'))) onDelete()
            }}
          >
            {t('bu.todo.action.delete')}
          </button>
        ) : null}
      </section>

      {editing ? (
        <form
          className="space-y-2 rounded-md border border-border p-3"
          onSubmit={(event) => {
            event.preventDefault()
            setEditing(false)
            onEdit({ rev: todo.rev, title, problem, details, priority })
          }}
        >
          <label className="block text-sm">
            <span className="mb-1 block">{t('bu.todo.field.title')}</span>
            <input className="w-full rounded border border-border bg-background px-2 py-1.5" value={title} onChange={(e) => setTitle(e.target.value)} required />
          </label>
          <label className="block text-sm">
            <span className="mb-1 block">{t('bu.todo.field.problem')}</span>
            <input className="w-full rounded border border-border bg-background px-2 py-1.5" value={problem} onChange={(e) => setProblem(e.target.value)} required />
          </label>
          <label className="block text-sm">
            <span className="mb-1 block">{t('bu.todo.field.priority')}</span>
            <select
              className="w-full rounded border border-border bg-background px-2 py-1.5"
              value={priority}
              onChange={(e) => setPriority(e.target.value)}
            >
              <option value="">{t('bu.todo.priority.unset')}</option>
              {['P0', 'P1', 'P2', 'P3'].map((p) => (
                <option key={p} value={p}>{t(`bu.todo.priority.${p}`)}</option>
              ))}
            </select>
          </label>
          <label className="block text-sm">
            <span className="mb-1 block">{t('bu.todo.field.details')}</span>
            <textarea className="w-full rounded border border-border bg-background px-2 py-1.5" rows={3} value={details} onChange={(e) => setDetails(e.target.value)} />
          </label>
          <button type="submit" className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground">
            {t('bu.todo.form.save')}
          </button>
        </form>
      ) : null}

      <section>
        <h3 className="text-sm font-medium">{t('bu.todo.field.history')}</h3>
        {changes.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('bu.todo.history.empty')}</p>
        ) : (
          <ol className="space-y-1 text-sm">
            {changes.map((change) => (
              <li key={change.seq} className="flex flex-wrap gap-2">
                <span className="text-muted-foreground">{formatWhen(change.at)}</span>
                <span className="font-medium">{t(`bu.todo.change.${change.kind}`)}</span>
                <span>{change.actor}</span>
                {change.from || change.to ? (
                  <span className="text-muted-foreground">
                    {change.from} → {change.to}
                  </span>
                ) : null}
                {change.reason ? <span className="text-muted-foreground">“{change.reason}”</span> : null}
              </li>
            ))}
          </ol>
        )}
      </section>
    </aside>
  )
}
