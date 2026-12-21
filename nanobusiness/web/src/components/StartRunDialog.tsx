import { useEffect, useState } from 'react'
import { buApi, BuApiError, type AssetBinding } from '../lib/buApi'
import { buildParams, initialValues, type ParamInput } from '../lib/buParams'
import { useBuResource } from '../hooks/useBuResource'
import type { PanelContext } from '../contract'
import { SelectField, NONE_VALUE } from './SelectField'

/**
 * The one place an instance is started from the console.
 *
 * Both the overview's "运行" and the workflow panel's row action open this
 * dialog through `?bu=&run=`, so there is one implementation of choosing a
 * workflow, filling the container parameters and submitting.
 */
type RunInputDraft = {
  type: 'none' | 'uri' | 'repo' | 'artifact'
  uri: string
  media: string
  url: string
  ref: string
  space: string
  work: string
}

const EMPTY_INPUT: RunInputDraft = { type: 'none', uri: '', media: '', url: '', ref: '', space: '', work: '' }

function inputLocator(d: RunInputDraft) {
  if (d.type === 'uri' && d.uri.trim()) {
    return { type: 'uri' as const, uri: d.uri.trim(), media_type: d.media.trim() || undefined }
  }
  if (d.type === 'repo' && d.url.trim()) {
    return { type: 'repo' as const, repo: { url: d.url.trim(), ref: d.ref.trim() || undefined } }
  }
  if (d.type === 'artifact' && d.space.trim()) {
    return { type: 'artifact' as const, artifact: { space: d.space.trim(), id: d.work.trim() || undefined } }
  }
  return undefined
}

export function StartRunDialog({
  ctx, buId, buName, initialWorkflow, open, onClose, onStarted,
}: {
  ctx: PanelContext
  buId?: string
  buName?: string
  initialWorkflow?: string
  open: boolean
  onClose: () => void
  onStarted: (workflowId: string) => void
}) {
  const ui = ctx.ui as Record<string, any>
  const { Button, Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } = ui
  // The console opens the dialog with a unit already chosen; the workbench
  // panel has no unit in context, so it offers the active ones first.
  const [targetBU, setTargetBU] = useState(buId ?? '')
  const units = useBuResource(
    () => (open && !buId ? buApi.library() : Promise.resolve({ rows: [], checks: [] })),
    [open, buId],
  )
  const activeUnits = (units.data?.rows ?? []).filter((u) => u.state === 'active')
  const options = useBuResource(
    () => (open && targetBU ? buApi.runOptions(targetBU) : Promise.resolve({ parameters: [], workflows: [] })),
    [open, targetBU],
  )
  const [workflowId, setWorkflowId] = useState(initialWorkflow ?? '')
  const [values, setValues] = useState<Record<string, ParamInput>>({})
  // Workflow-scope inputs: a run supplies them; a unit default never applies.
  const [inputs, setInputs] = useState<Record<string, RunInputDraft>>({})
  const [errors, setErrors] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')

  const published = (options.data?.workflows ?? []).filter((w) => w.published)
  const runInputs = published.find((w) => w.id === workflowId)?.run_inputs ?? []

  useEffect(() => {
    if (!open || !options.data) return
    const wanted = published.find((w) => w.id === initialWorkflow) ?? published[0]
    setWorkflowId(wanted?.id ?? '')
    setValues(initialValues(options.data.parameters))
    setInputs({})
    setErrors([])
    setFailure('')
    // published is derived from options.data; the effect keys off the data.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, options.data, initialWorkflow])

  const submit = async () => {
    const built = buildParams(options.data?.parameters ?? [], values)
    if (!targetBU) {
      setErrors([ctx.t('bu.console.startPickUnit')])
      return
    }
    if (!workflowId) {
      setErrors([ctx.t('bu.console.startNoPublished')])
      return
    }
    if (built.errors.length > 0) {
      setErrors(built.errors)
      return
    }
    const bindings: Record<string, AssetBinding> = {}
    const missingInputs: string[] = []
    for (const asset of runInputs) {
      const loc = inputLocator(inputs[asset] ?? EMPTY_INPUT)
      if (!loc) {
        missingInputs.push(asset)
        continue
      }
      bindings[asset] = { asset, read: loc }
    }
    if (missingInputs.length > 0) {
      setErrors([`${ctx.t('bu.start.inputsMissing')}：${missingInputs.join('、')}`])
      return
    }
    setErrors([])
    setFailure('')
    setBusy(true)
    try {
      const res = await buApi.start(targetBU, workflowId, built.params, `${targetBU}:${workflowId}:${Date.now()}`, bindings)
      onStarted(res.workflow?.id ?? '')
    } catch (err) {
      const code = err instanceof BuApiError ? err.code : ''
      const message = err instanceof Error ? err.message : String(err)
      if (code === 'bu_not_active') setFailure(ctx.t('bu.console.startNotActive'))
      else if (code === 'workflow_not_published') setFailure(ctx.t('bu.console.startNotPublished'))
      else if (code === 'bad_parameter') setFailure(`${ctx.t('bu.console.startBadParam')}：${message}`)
      else setFailure(message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next: boolean) => { if (!next) onClose() }}>
      <DialogContent data-start-run="" className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{ctx.t('bu.console.startTitle')}</DialogTitle>
          <DialogDescription>{buName || activeUnits.find((u) => u.id === targetBU)?.name || targetBU || ctx.t('bu.console.startPickUnit')} · {ctx.t('bu.console.startHint')}</DialogDescription>
        </DialogHeader>

        {options.loading && <div className="py-6 text-sm text-muted-foreground">{ctx.t('bu.console.loading')}</div>}
        {options.error && <div className="rounded-md border border-danger/40 p-3 text-sm text-danger">{options.error}</div>}

        {!options.loading && !options.error && published.length === 0 && (
          <div data-start-empty="" className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
            {ctx.t('bu.console.startNoPublished')}
          </div>
        )}

        {!buId && (
          <label className="flex flex-col gap-1 text-sm">
            <span className="text-xs text-muted-foreground">{ctx.t('bu.console.startUnit')}</span>
            <SelectField
              ui={ui}
              data-start-unit=""
              className="w-full"
              ariaLabel={ctx.t('bu.console.startUnit')}
              placeholder={ctx.t('bu.console.startPickUnit')}
              value={targetBU}
              options={activeUnits.map((u) => ({ value: u.id, label: u.name }))}
              onChange={(value) => setTargetBU(value)}
            />
          </label>
        )}

        {published.length > 0 && (
          <div className="flex flex-col gap-3">
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-xs text-muted-foreground">{ctx.t('bu.console.startWorkflow')}</span>
              <SelectField
                ui={ui}
                data-start-workflow=""
                className="w-full"
                ariaLabel={ctx.t('bu.console.startWorkflow')}
                value={workflowId}
                options={published.map((w) => ({ value: w.id, label: `${w.name} · ${w.tasks} 任务` }))}
                onChange={(value) => setWorkflowId(value)}
              />
            </label>

            {(options.data?.parameters ?? []).length > 0 && (
              <div className="flex flex-col gap-2">
                <div className="text-xs text-muted-foreground">{ctx.t('bu.console.startParams')}</div>
                {(options.data?.parameters ?? []).map((p) => (
                  <label key={p.id} data-start-field={p.id} className="flex flex-col gap-1 text-sm">
                    <span className="text-xs text-muted-foreground">
                      {p.id}{p.required ? ' *' : ''}{p.description ? ` · ${p.description}` : ''}
                    </span>
                    {p.type === 'boolean' ? (
                      <SelectField
                        ui={ui}
                        data-start-param={p.id}
                        className="w-full"
                        ariaLabel={p.id}
                        value={values[p.id] === true || values[p.id] === 'true' ? 'true' : 'false'}
                        options={[
                          { value: 'false', label: 'false' },
                          { value: 'true', label: 'true' },
                        ]}
                        onChange={(value) => setValues((prev) => ({ ...prev, [p.id]: value }))}
                      />
                    ) : p.enum && p.enum.length > 0 ? (
                      <SelectField
                        ui={ui}
                        data-start-param={p.id}
                        className="w-full"
                        ariaLabel={p.id}
                        value={String(values[p.id] ?? '') === '' ? NONE_VALUE : String(values[p.id])}
                        options={[
                          { value: NONE_VALUE, label: '—' },
                          ...p.enum.map((v) => ({ value: String(v), label: String(v) })),
                        ]}
                        onChange={(value) => setValues((prev) => ({ ...prev, [p.id]: value === NONE_VALUE ? '' : value }))}
                      />
                    ) : (
                      <input
                        type={p.type === 'number' ? 'number' : 'text'}
                        value={String(values[p.id] ?? '')}
                        onChange={(e) => setValues((prev) => ({ ...prev, [p.id]: e.target.value }))}
                        className="h-9 rounded-md border bg-background px-2 text-sm"
                      />
                    )}
                  </label>
                ))}
              </div>
            )}

            {runInputs.length > 0 && (
              <div className="flex flex-col gap-2" data-start-inputs="">
                <div className="text-xs text-muted-foreground">{ctx.t('bu.start.inputs')}</div>
                {runInputs.map((asset) => {
                  const d = inputs[asset] ?? EMPTY_INPUT
                  const patch = (next: Partial<RunInputDraft>) =>
                    setInputs((prev) => ({ ...prev, [asset]: { ...(prev[asset] ?? EMPTY_INPUT), ...next } }))
                  return (
                    <div key={asset} data-start-input={asset} className="flex flex-wrap items-center gap-1 text-xs">
                      <span className="w-40 truncate font-mono">{asset}</span>
                      <SelectField
                        ui={ui}
                        data-start-input-type={asset}
                        className="w-28"
                        ariaLabel={asset}
                        value={d.type}
                        options={[
                          { value: 'none', label: ctx.t('bu.start.pickType') },
                          { value: 'uri', label: 'uri' },
                          { value: 'repo', label: 'repo' },
                          { value: 'artifact', label: 'artifact' },
                        ]}
                        onChange={(value) => patch({ type: value as RunInputDraft['type'] })}
                      />
                      {d.type === 'uri' && (
                        <>
                          <input data-start-input-uri={asset} value={d.uri} onChange={(e) => patch({ uri: e.target.value })}
                            placeholder="https://…" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                          <input data-start-input-media={asset} value={d.media} onChange={(e) => patch({ media: e.target.value })}
                            placeholder={ctx.t('bu.binding.media')} className="h-8 w-32 rounded-md border bg-background px-2 text-xs" />
                        </>
                      )}
                      {d.type === 'repo' && (
                        <>
                          <input data-start-input-url={asset} value={d.url} onChange={(e) => patch({ url: e.target.value })}
                            placeholder="git@gitee.com:org/app.git" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                          <input data-start-input-ref={asset} value={d.ref} onChange={(e) => patch({ ref: e.target.value })}
                            placeholder="ref" className="h-8 w-24 rounded-md border bg-background px-2 text-xs" />
                        </>
                      )}
                      {d.type === 'artifact' && (
                        <>
                          <input data-start-input-space={asset} value={d.space} onChange={(e) => patch({ space: e.target.value })}
                            placeholder="space" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                          <input data-start-input-work={asset} value={d.work} onChange={(e) => patch({ work: e.target.value })}
                            placeholder="work" className="h-8 w-32 rounded-md border bg-background px-2 text-xs" />
                        </>
                      )}
                    </div>
                  )
                })}
                <div className="text-xs text-muted-foreground">{ctx.t('bu.start.inputsHint')}</div>
              </div>
            )}

            {errors.length > 0 && (
              <div data-start-errors="" className="rounded-md border border-danger/40 p-2 text-xs text-danger">
                {errors.join('；')}
              </div>
            )}
            {failure && (
              <div data-start-failure="" className="rounded-md border border-danger/40 p-2 text-xs text-danger">
                {failure}
              </div>
            )}
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>{ctx.t('bu.console.cancel')}</Button>
          <Button
            data-start-submit=""
            size="sm"
            disabled={busy || options.loading || published.length === 0}
            onClick={() => void submit()}
          >
            {busy ? ctx.t('bu.console.starting') : ctx.t('bu.console.startSubmit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
