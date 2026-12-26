import { useEffect, useState } from 'react'
import { buApi } from '../lib/buApi'
import {
  verdictState, verdictText, verdictVariant, type Verdict,
} from '../lib/assetVerdict'
import { digestStore, digestView, assetViewsKey, type DigestStore } from '../lib/assetDigest'
import { formatWindow, reasonText } from '../lib/buReasons'
import { labelOf } from '../lib/buDisplay'
import { canResumeTask, taskStateLabel } from '../lib/buStatus'
import { TaskProcess } from './TaskProcess'
import { SelectField } from './SelectField'
import { useBuResource } from '../hooks/useBuResource'
import { bodyText, reviewNeedsComment } from '../lib/taskBody'
import { submitOutcome } from '../lib/buTaskOutcome'
import { useVisiblePoll } from '../hooks/useVisiblePoll'
import type { Locator } from '../lib/buData'
import { timeText } from '../lib/buData'
import type { PanelContext } from '../contract'

type Draft = { type: 'inline' | 'uri' | 'artifact'; text: string; uri: string; space: string; work: string; seq: string }

const EMPTY: Draft = { type: 'inline', text: '', uri: '', space: '', work: '', seq: '0' }

/** formatSeconds renders a wait the panel may not have measured; a missing
 *  sample is an em dash, never "0 秒". */
function formatSeconds(sec: number | undefined, ctx: PanelContext): string {
  if (sec === undefined || !Number.isFinite(sec)) return ctx.t('bu.task.none')
  if (sec < 60) return `${Math.round(sec)} 秒`
  const minutes = Math.floor(sec / 60)
  const seconds = Math.round(sec % 60)
  if (minutes < 60) return seconds ? `${minutes} 分 ${seconds} 秒` : `${minutes} 分`
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  return rest ? `${hours} 小时 ${rest} 分` : `${hours} 小时`
}

function toLocator(draft: Draft): Locator {
  if (draft.type === 'inline') return { type: 'inline', text: draft.text.trim() }
  if (draft.type === 'uri') return { type: 'uri', uri: draft.uri.trim() }
  return {
    type: 'artifact',
    artifact: {
      space: draft.space.trim(), id: draft.work.trim(),
      seq: Number.parseInt(draft.seq, 10) || 0,
    },
  }
}

function locatorLabel(loc?: Locator): string {
  if (!loc) return ''
  if (loc.type === 'inline') return `inline · ${(loc.text ?? '').slice(0, 40)}`
  if (loc.type === 'uri') return `uri · ${loc.uri ?? ''}`
  return `artifact · ${loc.artifact?.space ?? ''}/${loc.artifact?.id ?? ''}${loc.artifact?.seq ? `#${loc.artifact.seq}` : ''}`
}

/**
 * One task, the place a person actually executes it: what to read, what to
 * write, the sentence that decides completion, then acknowledge / deliver / submit.
 *
 * A delivery is a locator, not bytes: inline text, a URI, or a work in the
 * artifact library. The service records where it lives; the platform never
 * stores the content itself.
 */
export function TaskDetail({
  ctx, taskId, buId, onBack, onChanged, variant = 'console',
}: {
  ctx: PanelContext
  taskId: string
  buId?: string
  onBack?: () => void
  onChanged?: () => void
  variant?: 'console' | 'workbench'
}) {
  const ui = ctx.ui as Record<string, any>
  const isWorkbench = variant === 'workbench'
  const { Button, Badge } = ui
  const task = useBuResource(() => buApi.task(taskId), [taskId])
  useVisiblePoll(task.reload, 5000)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [composing, setComposing] = useState(false)
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [outcome, setOutcome] = useState('done')
  const [comment, setComment] = useState('')
  // bodies keeps one asset's text per open row; null means "not asked yet",
  // an empty string means the address has no inline body to show.
  const [bodies, setBodies] = useState<Record<string, string | null>>({})

  // One read answers both row-level readings: the summary the upstream author
  // wrote for this task, and the verdict the gate carries. The summaries are
  // kept per task, so switching tasks cannot show the previous one's points
  // while the new read is still in flight; the verdicts keep their old
  // lifecycle (D-1) and are only replaced when a response arrives.
  const [verdicts, setVerdicts] = useState<Record<string, Verdict>>({})
  const [digests, setDigests] = useState<DigestStore>(() => digestStore(taskId, null))
  const detail = task.data
  const viewsKey = detail ? assetViewsKey(detail.reads, detail.writes) : ''
  const digestsInView = detail ? digestStore(detail.taskId, digests) : digests
  useEffect(() => {
    if (!detail) return
    let live = true
    setDigests((prev) => digestStore(detail.taskId, prev))
    buApi.taskAssetViews(detail.taskId, detail.reads, detail.writes)
      .then((views) => {
        if (!live) return
        setDigests({ taskId: detail.taskId, byAsset: views.digests })
        setVerdicts(views.verdicts)
      })
      .catch(() => {
        // taskAssetViews absorbs a failed read per asset; reaching here means the
        // page itself is gone, and the task read already says so.
      })
    return () => {
      live = false
    }
  }, [detail?.taskId, viewsKey])

  const run = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true)
    setNotice('')
    try {
      await fn()
      setNotice(done)
      task.reload()
      onChanged?.()
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const t = task.data
  if (!t) {
    return (
      <div data-bu-face="task" className="flex flex-col gap-3 p-4 text-sm">
        <div className="flex items-center gap-2">
          {onBack && <Button variant="ghost" size="sm" onClick={onBack}>← {ctx.t('bu.console.back')}</Button>}
          <span className="font-medium">{ctx.t('bu.task.title')}</span>
        </div>
        <div className="text-muted-foreground">
          {task.loading ? ctx.t('bu.console.loading') : task.error ? `${ctx.t('bu.console.error')}：${task.error}` : ctx.t('bu.task.notFound')}
        </div>
      </div>
    )
  }

  const isReview = t.preset === 'review'
  // The engine assigns the task; the assignee acknowledges it. There is no
  // acknowledge button any more, and a task that was never acknowledged is not
  // writable, so "submit" follows the same three states the server uses.
  const canAck = t.state === 'assigned'
  const canWork = t.state === 'in_progress' || (t.state === 'ready' && !!t.assignee)
  // The first dispatch is not a redispatch: five more is the whole budget.
  const canRedispatch = t.state === 'awaiting_human' && t.dispatchAttempts - 1 < 5
  const canResume = canResumeTask(t.state, t.stalled, t.dispatchAttempts)
  const reason = reasonText(t.block, t.description)
  const reasonLine = reason
    || (t.state === 'assigned' ? ctx.t('bu.task.assignedHint', { window: formatWindow(t.ackWindowSeconds, ctx.t) })
      : t.state === 'ready' ? ctx.t('bu.task.readyHint')
        : t.state === 'in_progress' ? ctx.t('bu.task.inProgress')
          : t.state === 'completed' ? ctx.t('bu.task.completed') : '')

  const draftFor = (asset: string): Draft => drafts[asset] ?? EMPTY
  const patchDraft = (asset: string, patch: Partial<Draft>) =>
    setDrafts((prev) => ({ ...prev, [asset]: { ...draftFor(asset), ...patch } }))

  const submit = async () => {
    const writes = t.writes.map((w) => w.asset)
    const missing = writes.filter((asset) => {
      const d = draftFor(asset)
      if (d.type === 'inline') return !d.text.trim()
      if (d.type === 'uri') return !d.uri.trim()
      return !d.space.trim() || !d.work.trim()
    })
    if (missing.length > 0) {
      setNotice(`${ctx.t('bu.task.missingWrites')}：${missing.join('、')}`)
      return
    }
    if (isReview && reviewNeedsComment(submitOutcome(true, outcome), comment)) {
      setNotice(tr('bu.task.commentRequired', 'A revise needs a comment'))
      return
    }
    setBusy(true)
    setNotice('')
    try {
      for (const asset of writes) {
        await buApi.putAsset(t.taskId, asset, toLocator(draftFor(asset)))
      }
      await buApi.submit(t.taskId, {
        outcome: submitOutcome(isReview, outcome),
        assets: writes,
        comment,
      })
      setComposing(false)
      setNotice(ctx.t('bu.task.submitted'))
      task.reload()
      onChanged?.()
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const toggleBody = async (asset: string) => {
    if (Object.prototype.hasOwnProperty.call(bodies, asset)) {
      setBodies((prev) => {
        const next = { ...prev }
        delete next[asset]
        return next
      })
      return
    }
    try {
      const body = await buApi.taskAsset(t.taskId, asset)
      setBodies((prev) => ({ ...prev, [asset]: bodyText(body?.access) }))
    } catch {
      setBodies((prev) => ({ ...prev, [asset]: '' }))
    }
  }

  // The shell owns the word list; a key it has not learned yet arrives as the
  // key itself. Falling back to English here keeps the panel readable while the
  // word list catches up, instead of printing "bu.task.viewBody" at a person.
  const tr = (key: string, fallback: string) => {
    const value = ctx.t(key)
    return value === key ? fallback : value
  }

  const back = () => onBack?.()

  // verdictBadge draws at most one label per row; the row itself always says
  // which of the four states it is in, badge or not.
  const verdictBadge = (asset: string) => {
    const verdict = verdicts[asset]
    if (!verdict) return null
    return (
      <Badge variant={verdictVariant(verdict)}>
        {verdictText(verdict, ctx.t)}
      </Badge>
    )
  }

  return (
    <div data-bu-face="task" data-task-id={t.taskId} className="flex flex-col gap-3 p-4 pb-16">
      <div className="flex items-start gap-3">
        {onBack && <Button variant="ghost" size="sm" onClick={back}>← {ctx.t('bu.console.back')}</Button>}
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-semibold">{labelOf(t.title, t.key)}</h2>
            <TaskProcess ctx={ctx} taskId={t.taskId} agentId={t.assignee?.startsWith('agent:') ? t.assignee.slice(6) : undefined} />
            <Badge
              data-task-state={t.state}
              data-task-stalled={t.stalled ? 'true' : undefined}
              variant={t.stalled ? 'danger' : t.state === 'completed' ? 'success' : t.state === 'in_progress' ? 'default' : t.state === 'ready' ? 'warning' : 'secondary'}
            >
              {ctx.t(taskStateLabel(t.state, t.stalled))}
            </Badge>
          </div>
          <div className="mt-1 text-xs text-muted-foreground">
            <span className="font-mono">{t.key}</span> · {t.bu}{buId ? ` · ${buId}` : ''} · {ctx.t('bu.task.run', { run: t.run })} · {ctx.t('bu.task.round', { round: t.round })}
            {t.lastActivityAt ? (
              <span data-task-last-activity=""> · {ctx.t('bu.task.lastActivity')} {timeText(t.lastActivityAt, new Date())}</span>
            ) : null}
          </div>
        </div>
      </div>

      <div className={isWorkbench ? 'flex flex-col gap-3' : 'grid grid-cols-1 gap-3 lg:grid-cols-3'}>
        <section data-task-block="reads" className="rounded-md border p-3">
          <h3 className="text-xs font-semibold">{ctx.t('bu.task.reads')}</h3>
          {t.reads.length === 0 && <div className="mt-1 text-sm text-muted-foreground">{ctx.t('bu.task.noReads')}</div>}
          {t.reads.map((r) => (
            <div
              key={r.asset}
              className="mt-1 text-sm"
              data-read-asset={r.asset}
              data-read-state={r.state}
              data-asset-verdict={verdictState(verdicts, r.asset)}
            >
              <div className="flex items-center gap-2">
                <span className="font-medium">{r.asset}</span>
                <Badge variant={r.state === 'ready' ? 'success' : r.state === 'stale' ? 'warning' : 'secondary'}>
                  {r.state === 'ready'
                    ? ctx.t('bu.task.readReady', { revision: r.latest ?? 0 })
                    : r.state === 'stale'
                      ? ctx.t('bu.task.readStale', { latest: r.latest ?? 0, required: r.revision ?? 0 })
                      : ctx.t('bu.task.readMissing')}
                </Badge>
                {verdictBadge(r.asset)}
              </div>
              <div className="text-xs text-muted-foreground">{r.locator ? locatorLabel(r.locator) : r.note}</div>
              {(() => {
                const view = digestView(digestsInView, r.asset)
                if (view === 'loading') return null
                return (
                  <div
                    data-read-digest={r.asset}
                    data-digest-state={view.state}
                    className="mt-1 text-xs text-muted-foreground break-words"
                  >
                    {view.state === 'present' ? (
                      <ul className="list-disc pl-4">
                        {view.items.map((item, i) => <li key={i} data-digest-item="">{item}</li>)}
                      </ul>
                    ) : (
                      <span>{ctx.t('bu.task.assetDigest.absent')}</span>
                    )}
                  </div>
                )
              })()}
              <div className="mt-1">
                <button
                  type="button"
                  data-read-body-toggle={r.asset}
                  className="text-xs text-primary"
                  onClick={() => void toggleBody(r.asset)}
                >
                  {Object.prototype.hasOwnProperty.call(bodies, r.asset) ? tr('bu.task.hideBody', 'Hide') : tr('bu.task.viewBody', 'View body')}
                </button>
                {Object.prototype.hasOwnProperty.call(bodies, r.asset) && (
                  <pre
                    data-read-body={r.asset}
                    className="mt-1 max-h-64 overflow-auto whitespace-pre-wrap rounded-md border bg-muted/30 p-2 text-xs"
                  >
                    {(bodies[r.asset] ?? '') === '' ? tr('bu.task.noBody', 'No body to show') : bodies[r.asset]}
                  </pre>
                )}
              </div>
            </div>
          ))}
        </section>
        <section data-task-block="writes" className="rounded-md border p-3">
          <h3 className="text-xs font-semibold">{ctx.t('bu.task.writes')}</h3>
          {t.writes.length === 0 && <div className="mt-1 text-sm text-muted-foreground">{ctx.t('bu.task.noWrites')}</div>}
          {t.writes.map((w) => (
            <div
              key={w.asset}
              className="mt-1 text-sm"
              data-write-asset={w.asset}
              data-write-state={w.state}
              data-asset-verdict={verdictState(verdicts, w.asset)}
            >
              <div className="flex items-center gap-2">
                <span className="font-medium">{w.asset}</span>
                <Badge variant={w.state === 'filled' ? 'success' : 'secondary'}>
                  {w.state === 'filled'
                    ? ctx.t('bu.task.writeFilled', { revision: w.revision ?? 0 })
                    : ctx.t('bu.task.writeEmpty')}
                </Badge>
                {verdictBadge(w.asset)}
              </div>
              {w.locator && (
                <div className="text-xs text-muted-foreground" data-write-locator={w.asset}>
                  {locatorLabel(w.locator)}
                </div>
              )}
              {w.budget?.over && (
                <div data-write-budget={w.asset} className="text-xs text-danger">
                  {ctx.t('bu.task.budgetOver', {
                    limit: w.budget.limit_bytes ?? w.budget.limit_lines ?? 0,
                    actual: w.budget.actual_bytes ?? w.budget.actual_lines ?? 0,
                    unit: w.budget.unit === 'bytes' ? '字节' : '行',
                  })}
                </div>
              )}
            </div>
          ))}
        </section>
        <section data-task-block="rework" className="rounded-md border p-3">
          <h3 className="text-xs font-semibold">{ctx.t('bu.task.rework', {
            count: t.rework.count,
            limit: t.rework.limit === undefined ? ctx.t('bu.task.reworkLimit') : t.rework.limit,
          })}</h3>
          <div className="mt-1 flex flex-col gap-0.5 text-xs text-muted-foreground">
            <span data-task-duration="dispatchToAck">
              {ctx.t('bu.task.duration.dispatchToAck', { value: formatSeconds(t.durations.dispatchToAckSec, ctx) })}
            </span>
            <span data-task-duration="ackToDeliver">
              {ctx.t('bu.task.duration.ackToDeliver', { value: formatSeconds(t.durations.ackToDeliverSec, ctx) })}
            </span>
            {t.rework.lastAt && (
              <span data-task-last-rework="">
                {ctx.t('bu.task.lastRework', { who: t.rework.lastBy ?? '—', at: t.rework.lastAt })}
              </span>
            )}
          </div>
        </section>
        <section data-task-block="evidence" className="rounded-md border p-3">
          <h3 className="text-xs font-semibold">
            证据清单：必填 {t.writes.filter((w) => w.required !== false).length} / 已交{' '}
            {t.writes.filter((w) => w.required !== false && w.state === 'filled').length} / 未交{' '}
            {t.writes.filter((w) => w.required !== false && w.state !== 'filled').length}
          </h3>
          <ul className="mt-1 flex flex-col gap-0.5 text-xs">
            {t.writes.map((w) => (
              <li key={w.asset} data-evidence={w.asset} data-evidence-required={w.required !== false ? '1' : '0'}>
                <span className="font-mono">{w.asset}</span>
                <span className="text-muted-foreground">
                  {' — '}{w.required !== false ? '必填' : '可选'} · {w.state === 'filled' ? w.note : '未交'}
                </span>
              </li>
            ))}
          </ul>
        </section>
      </div>

      {reasonLine && (
        <div
          data-ack-reason=""
          data-reason-code={t.block?.code ?? ''}
          className={`rounded-md border p-2 text-xs ${t.block && t.block.code !== 'ready' && t.block.code !== 'in_progress' ? 'border-danger/40 text-danger' : 'text-muted-foreground'}`}
        >
          {reasonLine}
        </div>
      )}

      {canRedispatch && (
        <Button
          data-task-redispatch=""
          variant="outline"
          size="sm"
          disabled={busy}
          onClick={() => void run(() => buApi.redispatch(t.taskId), ctx.t('bu.task.redispatchDone'))}
        >
          {ctx.t('bu.task.redispatch')}
        </Button>
      )}

      {canResume && (
        <Button
          data-task-resume=""
          variant="outline"
          size="sm"
          disabled={busy}
          onClick={() => void run(() => buApi.resume(t.taskId), ctx.t('bu.task.resumeDone'))}
        >
          {ctx.t('bu.task.resume')}
        </Button>
      )}

      {composing && (
        <div data-submit-form="" className="flex flex-col gap-3 rounded-md border p-3">
          <div className="text-sm font-medium">{ctx.t('bu.task.submitTitle')}</div>
          {t.writes.length === 0 && <div className="text-xs text-muted-foreground">{ctx.t('bu.task.noWritesHint')}</div>}
          {t.writes.map((w) => {
            const d = draftFor(w.asset)
            return (
              <div key={w.asset} data-locator-editor={w.asset} className="flex flex-col gap-1">
                <div className="flex items-center gap-2">
                  <span className="text-xs font-medium">{w.asset}</span>
                  {isWorkbench ? (
                    <SelectField
                      ui={ui}
                      data-locator-type={w.asset}
                      value={d.type}
                      options={[
                        { value: 'inline', label: ctx.t('bu.task.locator.inline') },
                        { value: 'uri', label: ctx.t('bu.task.locator.uri') },
                        { value: 'artifact', label: ctx.t('bu.task.locator.artifact') },
                      ]}
                      onChange={(value) => patchDraft(w.asset, { type: value as Draft['type'] })}
                    />
                  ) : (
                    <select
                      data-locator-type={w.asset}
                      value={d.type}
                      onChange={(e) => patchDraft(w.asset, { type: e.target.value as Draft['type'] })}
                      className="h-7 rounded-md border bg-background px-1.5 text-xs"
                    >
                      <option value="inline">{ctx.t('bu.task.locator.inline')}</option>
                      <option value="uri">{ctx.t('bu.task.locator.uri')}</option>
                      <option value="artifact">{ctx.t('bu.task.locator.artifact')}</option>
                    </select>
                  )}
                </div>
                {d.type === 'inline' && (
                  <textarea
                    data-locator-value={w.asset}
                    value={d.text}
                    onChange={(e) => patchDraft(w.asset, { text: e.target.value })}
                    placeholder={ctx.t('bu.task.submitPlaceholder')}
                    className="min-h-20 rounded-md border bg-background p-2 text-sm"
                  />
                )}
                {d.type === 'uri' && (
                  <input
                    data-locator-value={w.asset}
                    value={d.uri}
                    onChange={(e) => patchDraft(w.asset, { uri: e.target.value })}
                    placeholder="https://…"
                    className="h-8 rounded-md border bg-background px-2 text-sm"
                  />
                )}
                {d.type === 'artifact' && (
                  <div className="flex gap-2">
                    <input
                      data-locator-space={w.asset}
                      value={d.space}
                      onChange={(e) => patchDraft(w.asset, { space: e.target.value })}
                      placeholder={ctx.t('bu.task.locator.space')}
                      className="h-8 w-1/3 rounded-md border bg-background px-2 text-sm"
                    />
                    <input
                      data-locator-work={w.asset}
                      value={d.work}
                      onChange={(e) => patchDraft(w.asset, { work: e.target.value })}
                      placeholder={ctx.t('bu.task.locator.work')}
                      className="h-8 flex-1 rounded-md border bg-background px-2 text-sm"
                    />
                    <input
                      data-locator-seq={w.asset}
                      value={d.seq}
                      onChange={(e) => patchDraft(w.asset, { seq: e.target.value })}
                      placeholder={ctx.t('bu.task.locator.seq')}
                      className="h-8 w-16 rounded-md border bg-background px-2 text-sm"
                    />
                  </div>
                )}
              </div>
            )
          })}
          {isReview && (
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-xs text-muted-foreground">{tr('bu.task.comment', 'Review comment')}</span>
              <textarea
                data-submit-comment=""
                value={comment}
                onChange={(e) => setComment(e.target.value)}
                placeholder={tr('bu.task.commentPlaceholder', 'What should change?')}
                className="min-h-16 rounded-md border bg-background p-2 text-sm"
              />
            </label>
          )}
          {isReview && (
            <label className="flex items-center gap-2 text-sm">
              <span className="text-xs text-muted-foreground">{ctx.t('bu.task.outcome')}</span>
              {isWorkbench ? (
                <SelectField
                  ui={ui}
                  data-submit-outcome=""
                  ariaLabel={ctx.t('bu.task.outcome')}
                  value={submitOutcome(isReview, outcome)}
                  options={[
                    { value: 'approved', label: ctx.t('bu.task.approved') },
                    { value: 'revise', label: ctx.t('bu.task.revise') },
                    { value: 'rejected', label: ctx.t('bu.task.rejected') },
                  ]}
                  onChange={(value) => setOutcome(value)}
                />
              ) : (
                <select
                  data-submit-outcome=""
                  value={submitOutcome(isReview, outcome)}
                  onChange={(e) => setOutcome(e.target.value)}
                  className="h-8 rounded-md border bg-background px-2 text-sm"
                >
                  <option value="approved">{ctx.t('bu.task.approved')}</option>
                  <option value="revise">{ctx.t('bu.task.revise')}</option>
                  <option value="rejected">{ctx.t('bu.task.rejected')}</option>
                </select>
              )}
            </label>
          )}
          <div className="flex gap-2">
            <Button data-submit-confirm="" size="sm" disabled={busy} onClick={() => void submit()}>
              {busy ? ctx.t('bu.task.submitting') : ctx.t('bu.task.submitConfirm')}
            </Button>
            <Button variant="outline" size="sm" onClick={() => setComposing(false)}>{ctx.t('bu.console.cancel')}</Button>
          </div>
        </div>
      )}

      <div className="sticky bottom-0 -mx-4 flex flex-wrap gap-2 border-t bg-background px-4 py-2">
        <Button
          data-task-action="ack"
          size="sm"
          disabled={!canAck || busy}
          title={canAck ? ctx.t('bu.task.ackHint') : ctx.t('bu.task.ackWrongState')}
          onClick={() => void run(() => buApi.ack(t.taskId), ctx.t('bu.task.acked'))}
        >
          {ctx.t('bu.task.ack')}
        </Button>
        <Button
          data-task-action="submit"
          size="sm"
          disabled={!canWork || busy}
          title={canWork ? ctx.t('bu.task.submitTitle') : ctx.t('bu.task.ackFirst')}
          onClick={() => setComposing(true)}
        >
          {ctx.t('bu.task.submit')}
        </Button>
        <Button
          data-task-action="nudge"
          variant="ghost"
          size="sm"
          disabled={busy || !(t.block?.code === 'waiting_join' || t.block?.code === 'inputs_missing')}
          onClick={() => setNotice(ctx.t('bu.task.nudged'))}
        >
          {ctx.t('bu.task.nudge')}
        </Button>
      </div>

      {t.leaseUntil && <div className="text-xs text-muted-foreground">{ctx.t('bu.task.leaseUntil', { at: t.leaseUntil })}</div>}
      {notice && <div data-task-notice="" className="rounded-md border p-2 text-xs">{notice}</div>}
      <p className="text-xs text-muted-foreground">{t.agentView}</p>
    </div>
  )
}
