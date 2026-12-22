import { useEffect, useState } from 'react'
import type { ApiAgentRef, CronTask, CronWrite } from '../../lib/cronApi'
import { agentLabel, mergeServerEnabled, parseAtInput, toAtInput } from '../../lib/cronApi'
import { SelectField, type UiKit } from '../SelectField'

type Props = {
  ui: UiKit
  // task=null with creating=true opens the new-task form in the right column.
  task: CronTask | null
  creating: boolean
  agents: ApiAgentRef[]
  busy?: boolean
  error?: string
  onSave: (input: CronWrite) => Promise<boolean> | void
  onDelete: () => void
  onToggle: (enabled: boolean) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

type Draft = {
  name: string
  message: string
  agentId: string
  mode: string
  kind: 'every' | 'cron' | 'at'
  everySeconds: string
  cronExpr: string
  atInput: string
  enabled: boolean
}

function draftFrom(task: CronTask | null): Draft {
  if (!task) {
    return {
      name: '', message: '', agentId: '', mode: 'follow', kind: 'every',
      everySeconds: '60', cronExpr: '', atInput: '', enabled: true,
    }
  }
  const kind = task.schedule.kind === 'cron' || task.schedule.kind === 'at' ? task.schedule.kind : 'every'
  return {
    name: task.name,
    message: task.message,
    agentId: task.agent_id,
    mode: task.mode === 'build' || task.mode === 'plan' ? task.mode : 'follow',
    kind,
    everySeconds: String(Math.max(1, Math.round((task.schedule.every_ms ?? 60000) / 1000))),
    cronExpr: task.schedule.expr ?? '',
    atInput: toAtInput(task.schedule.at_ms),
    enabled: task.enabled,
  }
}

// The scheduled-task detail editor (right column): the six editable fields of
// C-05 edited inline (G-2, T-11). A failed save keeps the draft — the parent
// passes the server's message in `error` and this form never resets on failure.
export function CronTaskDetail({ ui, task, creating, agents, busy, error, onSave, onDelete, onToggle, t }: Props) {
  const taskId = creating ? '__new__' : task?.id ?? ''
  const [draft, setDraft] = useState<Draft>(() => draftFrom(task))

  useEffect(() => {
    setDraft(draftFrom(task))
    // Reset only when the selection changes; typing must survive parent renders.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [taskId, creating])

  // The top enable/disable button changes task.enabled without changing the
  // selection. Sync only the checkbox so the next save sends the server's
  // current value and never silently re-enables (or disables) the task (B2).
  useEffect(() => {
    setDraft((current) => mergeServerEnabled(current, task))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [task?.enabled, taskId])

  if (!task && !creating) {
    return <p data-cron-select="" className="p-4 text-xs text-muted-foreground">{t('bu.cron.select')}</p>
  }

  const patch = (next: Partial<Draft>) => setDraft((current) => ({ ...current, ...next }))

  const submit = async () => {
    let schedule: CronWrite['schedule']
    if (draft.kind === 'every') {
      const seconds = Number(draft.everySeconds)
      schedule = { kind: 'every', every_ms: Number.isFinite(seconds) ? seconds * 1000 : 0 }
    } else if (draft.kind === 'cron') {
      schedule = { kind: 'cron', expr: draft.cronExpr }
    } else {
      schedule = { kind: 'at', at_ms: parseAtInput(draft.atInput) ?? 0 }
    }
    await onSave({
      name: draft.name,
      message: draft.message,
      agent_id: draft.agentId,
      schedule,
      mode: draft.mode === 'follow' ? '' : draft.mode,
      enabled: draft.enabled,
    })
  }

  const agentOptions = agents.map((a) => ({ value: a.id, label: agentLabel(a) }))

  return (
    <div data-cron-detail="" className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <div className="flex items-center justify-between border-b px-3 py-2">
        <span className="text-sm font-medium">{creating ? t('bu.cron.new') : task?.name}</span>
        {task ? (
          <span className="flex gap-2">
            <ui.Button data-cron-toggle="" size="sm" variant="outline" disabled={busy} onClick={() => onToggle(!task.enabled)}>
              {task.enabled ? t('bu.cron.disable') : t('bu.cron.enable')}
            </ui.Button>
            <ui.Button data-cron-delete="" size="sm" variant="outline" disabled={busy} onClick={onDelete}>
              {t('bu.cron.delete')}
            </ui.Button>
          </span>
        ) : null}
      </div>
      <div className="flex flex-col gap-3 p-3 text-xs">
        <label className="flex flex-col gap-1">
          <span className="text-muted-foreground">{t('bu.cron.field.name')}</span>
          <input
            data-cron-field="name"
            className="h-8 rounded-md border px-2"
            value={draft.name}
            onChange={(e) => patch({ name: e.target.value })}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted-foreground">{t('bu.cron.field.message')}</span>
          <textarea
            data-cron-field="message"
            className="min-h-20 rounded-md border px-2 py-1"
            value={draft.message}
            onChange={(e) => patch({ message: e.target.value })}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted-foreground">{t('bu.cron.field.agent')}</span>
          <SelectField
            ui={ui}
            data-cron-field="agent"
            ariaLabel={t('bu.cron.field.agent')}
            placeholder={t('bu.cron.field.agent')}
            value={draft.agentId}
            options={agentOptions}
            onChange={(value) => patch({ agentId: value })}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted-foreground">{t('bu.cron.field.schedule')}</span>
          <SelectField
            ui={ui}
            data-cron-field="schedule-kind"
            ariaLabel={t('bu.cron.field.schedule')}
            value={draft.kind}
            options={[
              { value: 'every', label: t('bu.cron.schedule.every') },
              { value: 'cron', label: t('bu.cron.schedule.cron') },
              { value: 'at', label: t('bu.cron.schedule.at') },
            ]}
            onChange={(value) => patch({ kind: value as Draft['kind'] })}
          />
        </label>
        {draft.kind === 'every' ? (
          <label className="flex flex-col gap-1">
            <span className="text-muted-foreground">{t('bu.cron.field.everySeconds')}</span>
            <input
              data-cron-field="every-seconds"
              type="number"
              min={1}
              className="h-8 rounded-md border px-2"
              value={draft.everySeconds}
              onChange={(e) => patch({ everySeconds: e.target.value })}
            />
          </label>
        ) : null}
        {draft.kind === 'cron' ? (
          <label className="flex flex-col gap-1">
            <span className="text-muted-foreground">{t('bu.cron.field.cronExpr')}</span>
            <input
              data-cron-field="cron-expr"
              className="h-8 rounded-md border px-2"
              placeholder="0 9 * * *"
              value={draft.cronExpr}
              onChange={(e) => patch({ cronExpr: e.target.value })}
            />
          </label>
        ) : null}
        {draft.kind === 'at' ? (
          <label className="flex flex-col gap-1">
            <span className="text-muted-foreground">{t('bu.cron.field.at')}</span>
            <input
              data-cron-field="at"
              type="datetime-local"
              className="h-8 rounded-md border px-2"
              value={draft.atInput}
              onChange={(e) => patch({ atInput: e.target.value })}
            />
          </label>
        ) : null}
        <label className="flex flex-col gap-1">
          <span className="text-muted-foreground">{t('bu.cron.field.mode')}</span>
          <SelectField
            ui={ui}
            data-cron-field="mode"
            ariaLabel={t('bu.cron.field.mode')}
            value={draft.mode}
            options={[
              { value: 'follow', label: t('bu.cron.mode.follow') },
              { value: 'build', label: t('bu.cron.mode.build') },
              { value: 'plan', label: t('bu.cron.mode.plan') },
            ]}
            onChange={(value) => patch({ mode: value })}
          />
        </label>
        <label className="flex items-center gap-2">
          <input
            data-cron-field="enabled"
            type="checkbox"
            checked={draft.enabled}
            onChange={(e) => patch({ enabled: e.target.checked })}
          />
          <span>{t('bu.cron.field.enabled')}</span>
        </label>
        {error ? (
          <div data-cron-error="" className="rounded-md border border-danger/40 p-2 text-danger">
            {error}
          </div>
        ) : null}
        <div className="flex justify-end">
          <ui.Button data-cron-save="" size="sm" disabled={busy} onClick={submit}>
            {t('bu.cron.save')}
          </ui.Button>
        </div>
      </div>
    </div>
  )
}
