// The four content pages. Each is a full table plus one drawer per row: the
// table answers "what is in this unit", the drawer is where it is changed.
//
// The component owns "which row is open"; the document itself lives above it,
// so a save is one patch callback and the page re-renders the whole console
// from the new draft.
import { useState } from 'react'
import type { PanelContext } from '../../contract'
import {
  addAsset,
  addParameter,
  addRole,
  addWorkflow,
  listAssets,
  listParameters,
  removeAsset,
  removeParameter,
  removeRole,
  removeWorkflow,
  uniqueID,
  updateAsset,
  updateParameter,
  updateRole,
  updateWorkflow,
  type AssetLoc,
  type AssetSpec,
  type BusinessUnitSpec,
  type ParamLoc,
  type ParameterSpec,
  type RoleSpec,
  type SpecDoc,
  type WorkflowSpec,
} from '../../lib/buDraft'
import { labelOf } from '../../lib/buDisplay'
import { AssetForm } from './AssetForm'
import { ParameterForm } from './ParameterForm'
import { RoleForm } from './RoleForm'
import { WorkflowForm } from './WorkflowForm'

type Ui = Record<string, any>

export type ContentTab = 'workflows' | 'parameters' | 'assets' | 'roles'

type Open =
  | { kind: 'parameter'; loc: ParamLoc; index: number; value: ParameterSpec; isNew: boolean; scopeName: string }
  | { kind: 'asset'; loc: AssetLoc; index: number; value: AssetSpec; isNew: boolean; scopeName: string; scope: string }
  | { kind: 'role'; index: number; value: RoleSpec; isNew: boolean }
  | { kind: 'workflow'; index: number; value: WorkflowSpec; isNew: boolean }
  | null

export function ContentArea({ ctx, tab, doc, onDoc, editing, onStartEdit, boundRoles, onOpenBindings, onOpenWorkflow, buId, dirty, onRenamed }: {
  ctx: PanelContext
  tab: ContentTab
  doc: SpecDoc
  onDoc: (doc: SpecDoc) => void
  editing: boolean
  onStartEdit: () => void
  boundRoles: Set<string>
  onOpenBindings: () => void
  onOpenWorkflow: (id: string) => void
  buId?: string
  dirty?: boolean
  onRenamed?: () => void
}) {
  const { Button, Badge, Card, Table, TableHeader, TableBody, TableRow, TableHead, TableCell, EmptyState } = ctx.ui as Ui
  const bu: BusinessUnitSpec = doc.business_unit
  const [open, setOpen] = useState<Open>(null)
  const [addScope, setAddScope] = useState('unit')

  const begin = () => { if (!editing) onStartEdit() }
  const close = () => setOpen(null)

  const workflows = bu.workflows ?? []
  const roles = bu.roles ?? []
  const roleIDs = roles.map((r) => r.id)

  const openNew = () => {
    begin()
    if (tab === 'parameters') {
      const loc: ParamLoc = addScope === 'unit' ? { scope: 'unit' } : { scope: 'workflow', wfIndex: Number(addScope.slice(3)) }
      const existing = (loc.scope === 'unit' ? bu.parameters : workflows[loc.wfIndex]?.parameters)?.map((p) => p.id) ?? []
      setOpen({
        kind: 'parameter', loc, index: -1, isNew: true,
        value: { id: uniqueID('param', existing), type: 'string' },
        scopeName: loc.scope === 'unit' ? '' : (workflows[loc.wfIndex]?.name ?? ''),
      })
      return
    }
    if (tab === 'assets') {
      const ids = (bu.assets ?? []).map((a) => a.id)
      for (const wf of workflows) {
        for (const a of wf.assets ?? []) ids.push(a.id)
        for (const t of wf.tasks ?? []) for (const a of t.assets ?? []) ids.push(a.id)
      }
      const id = uniqueID('asset', ids)
      let loc: AssetLoc = { scope: 'unit' }
      let scopeName = ''
      let scope = 'unit'
      if (addScope.startsWith('wf:')) {
        const wfIndex = Number(addScope.slice(3))
        loc = { scope: 'workflow', wfIndex }
        scopeName = workflows[wfIndex]?.name ?? ''
        scope = 'workflow'
      } else if (addScope.startsWith('task:')) {
        const [, wfRaw, taskRaw] = addScope.split(':')
        const wfIndex = Number(wfRaw)
        const taskIndex = Number(taskRaw)
        loc = { scope: 'task', wfIndex, taskIndex }
        const t = workflows[wfIndex]?.tasks?.[taskIndex]
        scopeName = `${workflows[wfIndex]?.name ?? ''} / ${t?.title ?? t?.id ?? ''}`
        scope = 'task'
      }
      setOpen({ kind: 'asset', loc, index: -1, isNew: true, scope, scopeName, value: { id, name: id } })
      return
    }
    if (tab === 'roles') {
      setOpen({ kind: 'role', index: -1, isNew: true, value: { id: uniqueID('role', roleIDs), name: '', kind: 'human', default_prompt: '' } })
      return
    }
    setOpen({
      kind: 'workflow', index: -1, isNew: true,
      value: { id: uniqueID('wf', workflows.map((w) => w.id)), name: '', description: '', intent: { desired: '', acceptance: '', evaluator: '' }, tasks: [], transitions: [] },
    })
  }

  const remove = (what: string, run: () => void) => {
    if (!window.confirm(ctx.t('bu.console.form.deleteConfirm', { what }))) return
    run()
  }

  const editButton = (label: string, onClick: () => void) => (
    <Button
      variant="ghost"
      size="sm"
      data-row-edit=""
      onClick={(event: { stopPropagation: () => void }) => { event.stopPropagation(); begin(); onClick() }}
    >
      {label}
    </Button>
  )

  const body = () => {
    if (tab === 'workflows') {
      if (workflows.length === 0) return <EmptyState title={ctx.t('bu.console.content.noWorkflows')} />
      return (
        <Table>
          <TableHeader><TableRow>
            <TableHead>{ctx.t('bu.console.form.name')}</TableHead>
            <TableHead>{ctx.t('bu.console.content.tasksUnit')}</TableHead>
            <TableHead>{ctx.t('bu.console.content.transitionsUnit')}</TableHead>
            <TableHead>{ctx.t('bu.console.content.assets')}</TableHead>
            <TableHead />
          </TableRow></TableHeader>
          <TableBody>
            {workflows.map((wf, index) => (
              <TableRow key={wf.id} data-content-row={`workflows:${wf.id}`} data-content-workflow={wf.id} className="cursor-pointer" onClick={() => onOpenWorkflow(wf.id)}>
                <TableCell>
                  <div className="text-sm">{labelOf(wf.name, wf.id)}</div>
                  <div className="font-mono text-xs text-muted-foreground">{wf.id}</div>
                </TableCell>
                <TableCell className="text-xs">{(wf.tasks ?? []).length}</TableCell>
                <TableCell className="text-xs">{(wf.transitions ?? []).length}</TableCell>
                <TableCell className="text-xs">{(wf.assets ?? []).length}</TableCell>
                <TableCell className="text-right">
                  {editButton(ctx.t('bu.console.form.edit'), () => setOpen({ kind: 'workflow', index, value: wf, isNew: false }))}
                  <Button variant="ghost" size="sm" className="text-danger" data-row-delete="" onClick={(event: { stopPropagation: () => void }) => { event.stopPropagation(); remove(wf.name || wf.id, () => onDoc(removeWorkflow(doc, index))) }}>×</Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )
    }

    if (tab === 'parameters') {
      const rows = listParameters(bu)
      if (rows.length === 0) return <EmptyState title={ctx.t('bu.console.content.noParameters')} />
      return (
        <Table>
          <TableHeader><TableRow>
            <TableHead>id</TableHead>
            <TableHead>{ctx.t('bu.console.form.scope')}</TableHead>
            <TableHead>{ctx.t('bu.console.form.type')}</TableHead>
            <TableHead>{ctx.t('bu.console.content.required')}</TableHead>
            <TableHead>{ctx.t('bu.console.form.default')}</TableHead>
            <TableHead>{ctx.t('bu.console.form.description')}</TableHead>
            <TableHead />
          </TableRow></TableHeader>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.key} data-content-row={`parameters:${row.key}`} data-content-parameter={row.value.id} className="cursor-pointer" onClick={() => { begin(); setOpen({ kind: 'parameter', loc: { scope: row.scope === 'unit' ? 'unit' : 'workflow', wfIndex: row.wfIndex } as ParamLoc, index: row.index, value: row.value, isNew: false, scopeName: row.scopeName }) }}>
                <TableCell className="font-mono text-xs">{row.value.id}</TableCell>
                <TableCell className="text-xs">{row.scopeName || ctx.t('bu.console.content.unitScope')}</TableCell>
                <TableCell className="text-xs">{row.value.type ?? 'string'}</TableCell>
                <TableCell className="text-xs">{row.value.required ? '✓' : ''}</TableCell>
                <TableCell className="text-xs">{row.value.default === undefined ? '' : String(row.value.default)}</TableCell>
                <TableCell className="max-w-56 truncate text-xs text-muted-foreground">{row.value.description ?? ''}</TableCell>
                <TableCell className="text-right">{editButton(ctx.t('bu.console.form.edit'), () => undefined)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )
    }

    if (tab === 'assets') {
      const rows = listAssets(bu)
      if (rows.length === 0) return <EmptyState title={ctx.t('bu.console.content.noAssets')} />
      return (
        <Table>
          <TableHeader><TableRow>
            <TableHead>id</TableHead>
            <TableHead>{ctx.t('bu.console.form.name')}</TableHead>
            <TableHead>{ctx.t('bu.console.form.scope')}</TableHead>
            <TableHead>{ctx.t('bu.console.form.kind')}</TableHead>
            <TableHead />
          </TableRow></TableHeader>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.key} data-content-row={`assets:${row.key}`} data-content-asset={row.value.id} className="cursor-pointer" onClick={() => { begin(); setOpen({ kind: 'asset', loc: assetLoc(row), index: row.index, isNew: false, scope: row.scope, scopeName: row.scopeName, value: row.value }) }}>
                <TableCell className="font-mono text-xs">{row.value.id}</TableCell>
                <TableCell className="text-sm">{row.value.name ?? ''}</TableCell>
                <TableCell className="text-xs">{row.scopeName || ctx.t('bu.console.content.unitScope')}</TableCell>
                <TableCell className="text-xs"><Badge variant="secondary">{row.value.kind ?? '—'}</Badge></TableCell>
                <TableCell className="text-right">{editButton(ctx.t('bu.console.form.edit'), () => undefined)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )
    }

    if (roles.length === 0) return <EmptyState title={ctx.t('bu.console.noRoles')} />
    return (
      <Table>
        <TableHeader><TableRow>
          <TableHead>id</TableHead>
          <TableHead>{ctx.t('bu.console.form.name')}</TableHead>
          <TableHead>{ctx.t('bu.console.form.kind')}</TableHead>
          <TableHead>{ctx.t('bu.console.grid.referenced')}</TableHead>
          <TableHead>{ctx.t('bu.console.grid.bound')}</TableHead>
          <TableHead />
        </TableRow></TableHeader>
        <TableBody>
          {roles.map((role, index) => (
            <TableRow key={role.id} data-content-row={`roles:${role.id}`} data-content-role={role.id} className="cursor-pointer" onClick={() => { begin(); setOpen({ kind: 'role', index, value: role, isNew: false }) }}>
              <TableCell className="font-mono text-xs">{role.id}</TableCell>
              <TableCell className="text-sm">{role.name ?? ''}</TableCell>
              <TableCell className="text-xs"><Badge variant="secondary">{role.kind ?? 'human'}</Badge></TableCell>
              <TableCell className="text-xs">{granted(bu, role.id) ? '✓' : ''}</TableCell>
              <TableCell className="text-xs">{boundRoles.has(role.id) ? '✓' : ''}</TableCell>
              <TableCell className="text-right">
                {editButton(ctx.t('bu.console.form.edit'), () => undefined)}
                <Button variant="ghost" size="sm" onClick={(event: { stopPropagation: () => void }) => { event.stopPropagation(); onOpenBindings() }}>{ctx.t('bu.console.bind')}</Button>
                <Button variant="ghost" size="sm" className="text-danger" data-row-delete="" onClick={(event: { stopPropagation: () => void }) => { event.stopPropagation(); remove(role.name || role.id, () => onDoc(removeRole(doc, index))) }}>×</Button>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    )
  }

  const scopeChoices: { value: string; label: string }[] = [{ value: 'unit', label: ctx.t('bu.console.content.unitScope') }]
  if (tab === 'parameters' || tab === 'assets') {
    workflows.forEach((wf, index) => scopeChoices.push({ value: `wf:${index}`, label: wf.name || wf.id }))
  }
  if (tab === 'assets') {
    workflows.forEach((wf, wfIndex) => (wf.tasks ?? []).forEach((task, taskIndex) => {
      scopeChoices.push({ value: `task:${wfIndex}:${taskIndex}`, label: `${wf.name || wf.id} / ${task.title || task.id}` })
    }))
  }

  const count = tab === 'workflows' ? workflows.length : tab === 'parameters' ? listParameters(bu).length : tab === 'assets' ? listAssets(bu).length : roles.length

  return (
    <div data-bu-content-page={tab} className="flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center gap-2" data-bu-content="">
        <div className="text-sm font-semibold">{ctx.t(`bu.console.tab.${tab}`)}</div>
        <Badge variant="secondary">{count}</Badge>
        <div className="ml-auto flex items-center gap-2">
          <select
            data-add-scope=""
            value={addScope}
            onChange={(e) => setAddScope(e.target.value)}
            className="h-8 rounded-md border bg-background px-2 text-xs"
          >
            {scopeChoices.map((choice) => <option key={choice.value} value={choice.value}>{choice.label}</option>)}
          </select>
          <Button size="sm" data-content-add="" onClick={openNew}>{ctx.t('bu.console.form.add')}</Button>
        </div>
      </div>
      <Card className="overflow-hidden" data-content-list={tab}>{body()}</Card>

      {open?.kind === 'parameter' && (
        <ParameterForm
          key={`p:${open.isNew ? 'new' : `${open.loc.scope}:${open.index}`}`}
          ctx={ctx} open value={open.value} isNew={open.isNew} scopeName={open.scopeName}
          onClose={close}
          onSave={(value) => { onDoc(open.isNew ? addParameter(doc, open.loc, value) : updateParameter(doc, open.loc, value, open.index)); close() }}
          onDelete={open.isNew ? undefined : () => remove(open.value.id, () => { onDoc(removeParameter(doc, open.loc, open.index)); close() })}
        />
      )}
      {open?.kind === 'asset' && (
        <AssetForm
          key={`a:${open.isNew ? 'new' : open.scopeName + open.index}`}
          ctx={ctx} open value={open.value} isNew={open.isNew} scope={open.scope} scopeName={open.scopeName}
          onClose={close}
          onSave={(value) => { onDoc(open.isNew ? addAsset(doc, open.loc, value) : updateAsset(doc, open.loc, value, open.index)); close() }}
          onDelete={open.isNew ? undefined : () => remove(open.value.id, () => { onDoc(removeAsset(doc, open.loc, open.index)); close() })}
        />
      )}
      {open?.kind === 'role' && (
        <RoleForm
          key={`r:${open.isNew ? 'new' : open.index}`}
          ctx={ctx} open value={open.value} isNew={open.isNew}
          buId={buId} dirty={dirty} onRenamed={onRenamed}
          onClose={close}
          onSave={(value) => { onDoc(open.isNew ? addRole(doc, value) : updateRole(doc, open.index, value)); close() }}
          onDelete={open.isNew ? undefined : () => remove(open.value.id, () => { onDoc(removeRole(doc, open.index)); close() })}
        />
      )}
      {open?.kind === 'workflow' && (
        <WorkflowForm
          key={`w:${open.isNew ? 'new' : open.index}`}
          ctx={ctx} open value={open.value} isNew={open.isNew}
          onClose={close}
          onSave={(value) => { onDoc(open.isNew ? addWorkflow(doc, value) : updateWorkflow(doc, open.index, value)); close() }}
          onDelete={open.isNew ? undefined : () => remove(open.value.name || open.value.id, () => { onDoc(removeWorkflow(doc, open.index)); close() })}
        />
      )}
    </div>
  )
}

function assetLoc(row: { scope: string; wfIndex?: number; taskIndex?: number }): AssetLoc {
  if (row.scope === 'unit') return { scope: 'unit' }
  if (row.scope === 'workflow') return { scope: 'workflow', wfIndex: row.wfIndex ?? 0 }
  return { scope: 'task', wfIndex: row.wfIndex ?? 0, taskIndex: row.taskIndex ?? 0 }
}

function granted(bu: BusinessUnitSpec, roleID: string): boolean {
  for (const wf of bu.workflows ?? []) {
    for (const task of wf.tasks ?? []) {
      if (task.grant === `role:${roleID}`) return true
    }
  }
  return false
}
