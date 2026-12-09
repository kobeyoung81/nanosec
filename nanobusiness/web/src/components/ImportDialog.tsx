import { useEffect, useRef, useState } from 'react'
import { buApi } from '../lib/buApi'
import type { DraftView, ImportResult, TemplateCard } from '../lib/buApi'
import type { PanelContext } from '../contract'
import { bindingOptions, type AgentOption } from '../lib/bindingOptions'
import { checkTally } from '../lib/buData'

type Ui = Record<string, any>

/**
 * Import (or create) one business unit.
 *
 * The service owns the four states a draft moves through; this dialog only asks
 * for the file, shows the immutable check report, collects the role bindings
 * that block activation, and publishes. Creating from scratch is the same path
 * with a generated skeleton, so there is one code path for "how a unit is born".
 */
export function ImportDialog({
  ctx, open, mode, onClose, onImported,
}: {
  ctx: PanelContext
  open: boolean
  mode: 'import' | 'new'
  onClose: () => void
  onImported: (buId: string) => void
}) {
  const ui = ctx.ui as Ui
  const { Button, Badge, Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } = ui
  const [file, setFile] = useState<File | null>(null)
  const [result, setResult] = useState<ImportResult | null>(null)
  const [draft, setDraft] = useState<DraftView | null>(null)
  const [bindings, setBindings] = useState<Record<string, string>>({})
  const [initialBindings, setInitialBindings] = useState<Record<string, string>>({})
  const [agents, setAgents] = useState<AgentOption[]>([])
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')
  const [newId, setNewId] = useState('')
  const [newName, setNewName] = useState('')
  const [onlySpec, setOnlySpec] = useState(false)
  const [unitIdInput, setUnitIdInput] = useState('')
  const [unitNameInput, setUnitNameInput] = useState('')
  const inputRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => {
    let live = true
    void ctx.api.get<{ id: string; display_name?: string; name?: string }[]>('/me/agents', ctx.api.bases.user)
      .then((list) => {
        if (!live) return
        setAgents((list ?? []).map((a) => ({ id: a.id, name: a.display_name || a.name || a.id })))
      })
      .catch(() => undefined)
    return () => { live = false }
  }, [ctx.api])

  useEffect(() => {
    if (!open) return
    setFile(null)
    setResult(null)
    setDraft(null)
    setBindings({})
    setFailure('')
    setNewId('')
    setNewName('')
  }, [open, mode])

  const checks = result?.check?.checks ?? draft?.check?.checks ?? []
  const tally = checkTally(checks)
  const roles = draft?.spec?.business_unit?.roles ?? []

  const upload = async (picked: File) => {
    setBusy(true)
    setFailure('')
    try {
      const res = await buApi.importFile(picked, {
        createUnit: !onlySpec,
        unitId: onlySpec ? undefined : (unitIdInput.trim() || undefined),
        unitName: onlySpec ? undefined : (unitNameInput.trim() || undefined),
      })
      setResult(res)
      // "Store the definition only": there is no unit to bind or publish.
      if (!res.bu_id) return
      const d = await buApi.draft(res.draft_id)
      setDraft(d)
      // A second import (or an upgrade) must show the bindings that already
      // exist, not an empty column.
      const existing = await buApi.bindings(res.bu_id).catch(() => [])
      const seed: Record<string, string> = {}
      for (const role of d.spec?.business_unit?.roles ?? []) seed[role.id] = ''
      for (const b of existing) if (b.role in seed) seed[b.role] = b.principal
      setBindings(seed)
      setInitialBindings({ ...seed })
    } catch (err) {
      setFailure(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const createBlank = async () => {
    const id = newId.trim()
    const name = newName.trim()
    if (!id || !name) {
      setFailure(ctx.t('bu.import.needId'))
      return
    }
    const skeleton = {
      business_unit: {
        id, name, version: '0.1.0', description: '',
        parameters: [], roles: [], assets: [], workflows: [],
      },
    }
    const blob = new File([JSON.stringify(skeleton, null, 2)], `${id}.bu.json`, { type: 'application/json' })
    await upload(blob)
  }

  const saveBindings = async () => {
    if (!result) return
    const rows = Object.entries(bindings)
      .filter(([, principal]) => principal)
      .map(([role, principal]) => ({ role, principal }))
    setBusy(true)
    setFailure('')
    try {
      // Clearing or changing a seat removes the old row; the service treats a
      // missing row as the requested state.
      for (const [role, principal] of Object.entries(initialBindings)) {
        if (principal && bindings[role] !== principal) {
          await buApi.deleteBinding(result.bu_id, role, principal)
        }
      }
      if (rows.length > 0) await buApi.bind(result.draft_id, rows)
      const d = await buApi.draft(result.draft_id)
      setDraft(d)
      const after = await buApi.bindings(result.bu_id).catch(() => [])
      const seed: Record<string, string> = {}
      for (const role of d.spec?.business_unit?.roles ?? []) seed[role.id] = ''
      for (const b of after) if (b.role in seed) seed[b.role] = b.principal
      setBindings(seed)
      setInitialBindings({ ...seed })
    } catch (err) {
      setFailure(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const publish = async () => {
    if (!result) return
    setBusy(true)
    setFailure('')
    try {
      await buApi.activate(result.bu_id)
      onImported(result.bu_id)
      onClose()
    } catch (err) {
      setFailure(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next: boolean) => { if (!next) onClose() }}>
      <DialogContent data-import-dialog="" className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{mode === 'import' ? ctx.t('bu.console.import') : ctx.t('bu.console.new')}</DialogTitle>
          <DialogDescription>{ctx.t('bu.import.hint')}</DialogDescription>
        </DialogHeader>

        {!result && mode === 'import' && (
          <div className="flex flex-col gap-3">
            <label className="flex items-center gap-2 text-sm" data-import-only-spec="">
              <input
                type="checkbox"
                checked={onlySpec}
                onChange={(e) => setOnlySpec(e.target.checked)}
                className="h-4 w-4"
              />
              <span>{ctx.t('bu.import.onlySpec')}</span>
            </label>
            {!onlySpec && (
              <label className="flex flex-col gap-1 text-sm">
                <span className="text-xs text-muted-foreground">{ctx.t('bu.spec.unitName')}</span>
                <input
                  data-import-unit-name=""
                  value={unitNameInput}
                  onChange={(e) => setUnitNameInput(e.target.value)}
                  placeholder={ctx.t('bu.spec.unitNameHint')}
                  className="h-9 rounded-md border bg-background px-2 text-sm"
                />
              </label>
            )}
            {!onlySpec && (
              <label className="flex flex-col gap-1 text-sm">
                <span className="text-xs text-muted-foreground">{ctx.t('bu.spec.unitId')}</span>
                <input
                  data-import-unit-id=""
                  value={unitIdInput}
                  onChange={(e) => setUnitIdInput(e.target.value)}
                  placeholder={ctx.t('bu.import.unitIdHint')}
                  className="h-9 rounded-md border bg-background px-2 text-sm"
                />
              </label>
            )}
            <input
              ref={inputRef}
              data-import-file=""
              type="file"
              accept="application/json,.json"
              onChange={(e) => {
                const picked = e.target.files?.[0] ?? null
                setFile(picked)
                if (picked) void upload(picked)
              }}
              className="text-sm"
            />
            {file && <div className="text-xs text-muted-foreground">{file.name} · {(file.size / 1024).toFixed(1)} KB</div>}
            <div className="rounded-md border border-dashed p-3 text-xs text-muted-foreground">{ctx.t('bu.import.drag')}</div>
          </div>
        )}

        {!result && mode === 'new' && (
          <div className="flex flex-col gap-2">
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-xs text-muted-foreground">{ctx.t('bu.import.id')}</span>
              <input data-new-id="" value={newId} onChange={(e) => setNewId(e.target.value)} placeholder="software-team" className="h-9 rounded-md border bg-background px-2 text-sm" />
            </label>
            <label className="flex flex-col gap-1 text-sm">
              <span className="text-xs text-muted-foreground">{ctx.t('bu.import.name')}</span>
              <input data-new-name="" value={newName} onChange={(e) => setNewName(e.target.value)} placeholder={ctx.t('bu.import.namePlaceholder')} className="h-9 rounded-md border bg-background px-2 text-sm" />
            </label>
            <div className="text-xs text-muted-foreground">{ctx.t('bu.import.blankHint')}</div>
            <div><Button data-new-create="" size="sm" disabled={busy} onClick={() => void createBlank()}>{ctx.t('bu.import.create')}</Button></div>
          </div>
        )}

        {result && !result.bu_id && (
          <div data-import-spec-saved="" className="rounded-md border border-success/40 bg-success/5 p-3 text-sm">
            {result.spec_id} · #{result.spec_number}
          </div>
        )}

        {result?.bu_id && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center gap-2 text-sm">
              <span className="font-mono text-xs">{result.bu_id}</span>
              <Badge variant={tally.blocked > 0 ? 'danger' : tally.warned > 0 ? 'warning' : 'success'} data-import-checks="">
                {tally.passed}/{tally.total || '—'}
              </Badge>
              <span className="text-xs text-muted-foreground">
                {ctx.t('bu.import.blocked', { block: tally.blocked, warn: tally.warned })}
              </span>
            </div>
            {result.duplicated && <div className="text-xs text-muted-foreground">{ctx.t('bu.import.duplicate')}</div>}

            {roles.length > 0 && (
              <div className="flex flex-col gap-2">
                <div className="text-xs font-medium">{ctx.t('bu.import.bindings')}</div>
                {roles.map((r) => (
                  <div key={r.id} className="flex items-center gap-2 text-sm" data-import-role={r.id}>
                    <span className="w-40 truncate">{r.name || r.id}</span>
                    <Badge variant="secondary">{r.kind}</Badge>
                    <select
                      data-import-binding={r.id}
                      value={bindings[r.id] ?? ''}
                      onChange={(e) => setBindings((prev) => ({ ...prev, [r.id]: e.target.value }))}
                      className="ml-auto h-8 min-w-40 rounded-md border bg-background px-2 text-xs"
                    >
                      {bindingOptions(r.kind, agents, ctx.userId).map((choice) => (
                        <option key={choice.value} value={choice.value}>
                          {choice.value === ''
                            ? ctx.t('bu.console.unboundOne')
                            : choice.value.startsWith('u:')
                              ? ctx.t('bu.console.me')
                              : choice.label}
                        </option>
                      ))}
                    </select>
                  </div>
                ))}
                <div className="flex flex-wrap items-center gap-2">
                  <Button size="sm" variant="outline" disabled={busy} onClick={() => void saveBindings()}>{ctx.t('bu.console.saveBindings')}</Button>
                  <span className="text-xs text-muted-foreground">{ctx.t('bu.import.agentHint')}</span>
                </div>
                <div className="text-xs text-muted-foreground">{ctx.t('bu.import.membersHint')}</div>
              </div>
            )}

            {tally.blocked > 0 && (
              <div data-import-blocked="" className="rounded-md border border-danger/40 p-2 text-xs text-danger">
                {tally.blockers.map((b) => `${b.id} ${b.text}`).join('；')}
              </div>
            )}
            {failure && <div className="rounded-md border border-danger/40 p-2 text-xs text-danger">{failure}</div>}
          </div>
        )}

        {!result && failure && <div className="rounded-md border border-danger/40 p-2 text-xs text-danger">{failure}</div>}
        {busy && <div className="text-xs text-muted-foreground">{ctx.t('bu.console.loading')}</div>}

        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>{ctx.t('bu.console.cancel')}</Button>
          {result && !result.bu_id && (
            <Button data-import-spec-only="ok" size="sm" onClick={() => { onImported(''); onClose() }}>
              {ctx.t('bu.spec.notActivated')}
            </Button>
          )}
          {result?.bu_id && (
            <Button data-import-publish="" size="sm" disabled={busy || tally.blocked > 0} onClick={() => void publish()}>
              {ctx.t('bu.import.publish')}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** The empty organisation's four template cards. */
export function TemplateCards({ ctx, onInstalled }: { ctx: PanelContext; onInstalled: (buId: string) => void }) {
  const ui = ctx.ui as Ui
  const { Button, Badge, Card } = ui
  const [rows, setRows] = useState<TemplateCard[]>([])
  const [busy, setBusy] = useState('')
  const [failure, setFailure] = useState('')
  useEffect(() => {
    void buApi.templates().then(setRows).catch(() => setRows([]))
  }, [])
  if (rows.length === 0) return null
  return (
    <div className="flex flex-col gap-2">
      <div className="text-xs font-medium text-muted-foreground">{ctx.t('bu.console.fromTemplate')}</div>
      <div className="grid grid-cols-1 gap-2 md:grid-cols-2 lg:grid-cols-4">
        {rows.map((tpl) => (
          <Card key={tpl.id} className="flex flex-col gap-2 p-3" data-template-id={tpl.id}>
            <div className="flex items-center gap-2">
              <span className="text-sm font-semibold">{tpl.name}</span>
              <Badge variant="secondary">{tpl.maturity}</Badge>
            </div>
            <div className="text-xs text-muted-foreground">{tpl.summary}</div>
            <div className="text-xs text-muted-foreground">{tpl.steps} 步 · {tpl.participants.join(' / ')}</div>
            <Button
              data-template-install={tpl.id}
              size="sm"
              variant="outline"
              disabled={busy === tpl.id}
              onClick={() => {
                setBusy(tpl.id)
                setFailure('')
                void buApi.installTemplate(tpl.id)
                  .then((res) => onInstalled(res.bu_id))
                  .catch((err) => setFailure(err instanceof Error ? err.message : String(err)))
                  .finally(() => setBusy(''))
              }}
            >
              {ctx.t('bu.console.useTemplate')}
            </Button>
          </Card>
        ))}
      </div>
      {failure && <div className="text-xs text-danger">{failure}</div>}
    </div>
  )
}
