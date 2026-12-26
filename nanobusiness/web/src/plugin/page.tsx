import { useEffect, useMemo, useState } from 'react'
import './styles'
import { setBuToken } from '../lib/fetch'
import { setTranslator } from '../i18n'
import { buApi, type DefinitionData, type DraftView } from '../lib/buApi'
import type { BuRow, CheckRow } from '../lib/buFixtures'
import { checkSummary, statusLabelKey, statusTone } from '../lib/buStatus'
import { taskStateLabel } from '../lib/buStatus'
import { useBuResource } from '../hooks/useBuResource'
import { useVisiblePoll } from '../hooks/useVisiblePoll'
import { usePhone } from '../hooks/usePhone'
import type { PageContext } from '../contract'
import { StartRunDialog } from '../components/StartRunDialog'
import { TaskDetail } from '../components/TaskDetail'
import { ImportDialog, TemplateCards } from '../components/ImportDialog'
import { ProjectionGraph } from '../components/ProjectionGraph'
import { ContentArea, type ContentTab } from '../components/bu/ContentArea'
import { Overview } from '../components/bu/Overview'
import { SpecLibrary } from '../components/bu/SpecLibrary'
import { AssetBindingDrawer, type BindableAsset } from '../components/bu/AssetBindingDrawer'
import { TaskForm } from '../components/bu/TaskForm'
import { TransitionForm } from '../components/bu/TransitionForm'
import { UnitInfoForm } from '../components/bu/UnitInfoForm'
import {
  addTask, addTransition, listAssets, listRoles, parseSpec, removeTask, removeTransition,
  sameSpec, stringifySpec, uniqueID, updateTask, updateTransition, updateUnit,
  type SpecDoc, type TaskSpec, type TransitionSpec,
} from '../lib/buDraft'
import { toContent, toDefinition, timeText, type ApiSpec } from '../lib/buData'
import { labelOf, taskLabel } from '../lib/buDisplay'
import { bindingOptions } from '../lib/bindingOptions'

type Ui = Record<string, any>

const TABS = ['overview', 'workflows', 'parameters', 'assets', 'roles', 'design', 'tasks'] as const

/** formatSeconds renders an average wait; undefined is "no sample", which the
 *  caller prints as an em dash instead of a zero. */
function formatSeconds(sec: number | undefined): string | null {
  if (sec === undefined || !Number.isFinite(sec)) return null
  if (sec < 60) return `${Math.round(sec)} s`
  const minutes = Math.floor(sec / 60)
  if (minutes < 60) return `${minutes} min`
  const hours = Math.floor(minutes / 60)
  return `${hours} h ${minutes % 60} min`
}

function blankTask(tasks: TaskSpec[], roles: string[]): TaskSpec {
  return {
    id: uniqueID('task', tasks.map((t) => t.id)),
    title: '',
    preset: 'execute',
    grant: roles[0] ? `role:${roles[0]}` : '',
  }
}

function blankTransition(transitions: TransitionSpec[], tasks: TaskSpec[]): TransitionSpec {
  return {
    id: uniqueID('tr', transitions.map((t) => t.id)),
    on: { type: 'task.completed' },
    activate: tasks[0]?.id ?? '$end',
  }
}

function variantOf(state: string): string {
  const tone = statusTone(state)
  if (tone === 'success') return 'success'
  if (tone === 'warning') return 'warning'
  if (tone === 'danger') return 'danger'
  return 'secondary'
}

function counts(checks: CheckRow[]) {
  return {
    pass: checks.filter((c) => c.level === 'pass').length,
    block: checks.filter((c) => c.level === 'block').length,
    warn: checks.filter((c) => c.level === 'warn').length,
    total: checks.length,
  }
}

export function BusinessConsolePage({ ctx }: { ctx: PageContext }) {
  setBuToken(ctx.token)
  setTranslator(ctx.t)
  const phone = usePhone()
  // No console on a phone: the workbench task panel is the execution surface,
  // so a deep link lands there instead of a stripped-down copy.
  useEffect(() => {
    if (phone) ctx.navigate('/agent?panel=business.tasks')
  }, [phone, ctx.navigate])
  const ui = ctx.ui as Ui
  const {
    Button, Input, Badge, Card, CardHeader, CardTitle, CardContent,
    Table, TableHeader, TableBody, TableRow, TableHead, TableCell,
    Skeleton, EmptyState, Drawer, DrawerContent, DrawerFooter,
    Select, SelectTrigger, SelectValue, SelectContent, SelectItem,
    Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription,
  } = ui

  const queryBU = ctx.query.bu ?? ''
  const [autoId, setAutoId] = useState('')
  const [autoOff, setAutoOff] = useState(false)
  const selectedId = queryBU || autoId
  const view = ctx.query.view ?? 'overview'
  const runWorkflow = ctx.query.run ?? ''
  const runOpen = Boolean(runWorkflow)
  const taskId = ctx.query.task ?? ''
  const taskBU = ctx.query.bu ?? ''
  const taskState = ctx.query.state ?? ''
  const taskAssignee = ctx.query.assignee ?? ''
  const taskOverdue = ctx.query.overdue === '1'
  const taskQuery = ctx.query.q ?? ''
  const taskPage = Math.max(0, Number.parseInt(ctx.query.page ?? '0', 10) || 0)
  const [libTab, setLibTab] = useState<'units' | 'specs'>('units')
  const [assetBindOpen, setAssetBindOpen] = useState(false)
  const [renaming, setRenaming] = useState(false)
  const [renameValue, setRenameValue] = useState('')
  const [savingName, setSavingName] = useState(false)
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<'all' | 'active' | 'draft' | 'paused' | 'deleted'>('all')
  const [moreOpen, setMoreOpen] = useState(false)
  const [publishError, setPublishError] = useState('')
  const [bindingOpen, setBindingOpen] = useState(false)
  const [bindingDraft, setBindingDraft] = useState<Record<string, string>>({})
  const [bindingBusy, setBindingBusy] = useState(false)
  const [agents, setAgents] = useState<{ id: string; name: string }[]>([])
  const [designTab, setDesignTab] = useState<'tasks' | 'transitions' | 'projection' | 'checks' | 'versions'>('tasks')
  const [editing, setEditing] = useState(false)
  const [jsonText, setJsonText] = useState('')
  const [originalJson, setOriginalJson] = useState('')
  const [parseError, setParseError] = useState('')
  const [draftChecks, setDraftChecks] = useState<CheckRow[] | null>(null)
  const [saving, setSaving] = useState(false)
  const [railOpen, setRailOpen] = useState(true)
  const [importMode, setImportMode] = useState<'import' | 'new' | null>(null)
  const [checkWindow, setCheckWindow] = useState<'all' | 'today' | '7d'>('all')
  const [jsonOpen, setJsonOpen] = useState(false)
  const [unitOpen, setUnitOpen] = useState(false)
  const [taskOpen, setTaskOpen] = useState<number | null>(null)
  const [transitionOpen, setTransitionOpen] = useState<number | null>(null)

  const lib = useBuResource(() => buApi.library({ scope: filter === 'deleted' ? 'deleted' : 'live' }), [filter])
  const def = useBuResource<DefinitionData | null>(
    () => (selectedId ? buApi.definition(selectedId) : Promise.resolve(null)),
    [selectedId],
  )
  const bindings = useBuResource(
    () => (selectedId ? buApi.bindings(selectedId) : Promise.resolve([])),
    [selectedId],
  )
  const roles = useBuResource(
    () => (selectedId ? buApi.roles(selectedId) : Promise.resolve([])),
    [selectedId],
  )
  const runs = useBuResource(
    () => (selectedId ? buApi.runsFor(selectedId) : Promise.resolve({ rows: [], total: 0, counts: { running: 0, completed: 0, cancelled: 0 } })),
    [selectedId],
  )
  const versions = useBuResource(
    () => (selectedId ? buApi.versions(selectedId) : Promise.resolve([])),
    [selectedId],
  )
  const draftRes = useBuResource<{ draft: DraftView | null }>(
    () => (selectedId ? buApi.businessDraft(selectedId) : Promise.resolve({ draft: null })),
    [selectedId],
  )
  const diff = useBuResource(
    () => (selectedId ? buApi.diff(selectedId) : Promise.resolve(null)),
    [selectedId, versions.data?.length],
  )
  const taskList = useBuResource(
    () => buApi.tasks({
      buId: taskBU || undefined,
      state: taskState ? [taskState] : undefined,
      assignee: taskAssignee || undefined,
      overdue: taskOverdue,
      q: taskQuery || undefined,
      limit: 50,
      skip: taskPage * 50,
    }),
    [taskBU, taskState, taskAssignee, taskOverdue, taskQuery, taskPage],
  )

  const applyTaskFilter = (next: Partial<{ bu: string; state: string; assignee: string; overdue: boolean; q: string; page: number }>) => {
    const value = {
      bu: taskBU, state: taskState, assignee: taskAssignee,
      overdue: taskOverdue, q: taskQuery, page: 0, ...next,
    }
    const query = new URLSearchParams()
    if (value.bu) query.set('bu', value.bu)
    query.set('view', 'tasks')
    if (value.state) query.set('state', value.state)
    if (value.assignee) query.set('assignee', value.assignee)
    if (value.overdue) query.set('overdue', '1')
    if (value.q) query.set('q', value.q)
    if (value.page) query.set('page', String(value.page))
    go(`?${query.toString()}`)
  }
  const stats = useBuResource(() => buApi.stats(taskBU || selectedId || undefined), [selectedId, taskBU])
  const myInbox = useBuResource(() => buApi.inbox(), [])
  const myTasks = useBuResource(
    () => buApi.tasks({ assignee: `u:${ctx.userId}`, limit: 1 }),
    [ctx.userId],
  )
  const inboxCount = (myInbox.data?.rows ?? [])
    .filter((r) => r.state === 'ready' || r.state === 'awaiting_human' || r.assignee === `u:${ctx.userId}`).length
  const taskCount = myTasks.data?.total ?? 0

  const inWindow = (iso?: string): boolean => {
    if (checkWindow === 'all' || !iso) return true
    const at = new Date(iso).getTime()
    if (Number.isNaN(at)) return true
    if (checkWindow === 'today') return new Date(at).toDateString() === new Date().toDateString()
    return Date.now() - at <= 7 * 24 * 3600 * 1000
  }

  useVisiblePoll(() => {
    lib.reload()
    if (selectedId) {
      def.reload()
      bindings.reload()
      runs.reload()
      stats.reload()
    }
  }, 5000)

  const [defs, setDefs] = useState<Record<string, DefinitionData>>({})
  const ids = (lib.data?.rows ?? []).slice(0, 20).map((r) => r.id).join('|')
  useEffect(() => {
    if (!ids) return
    let live = true
    const list = ids.split('|')
    void Promise.all(list.map((id) =>
      buApi.definition(id).then((d) => [id, d] as const).catch(() => [id, null] as const),
    )).then((entries) => {
      if (!live) return
      const next: Record<string, DefinitionData> = {}
      for (const [id, d] of entries) if (d) next[id] = d
      setDefs(next)
    })
    return () => { live = false }
  }, [ids])

  const rows: BuRow[] = useMemo(() => {
    return (lib.data?.rows ?? []).map((row) => {
      const d = defs[row.id]
      if (!d) return row
      const c = counts(d.checks)
      return { ...row, ...c, tasks: d.tasks.length, transitions: d.transitions.length }
    })
  }, [lib.data, defs])

  const needle = query.trim().toLowerCase()
  const visible = rows.filter((r) =>
    (filter === 'deleted' ? Boolean(r.deletedAt) : (filter === 'all' || r.state === filter)) &&
    inWindow(r.changedIso) &&
    (!needle || r.name.toLowerCase().includes(needle) || r.id.toLowerCase().includes(needle)),
  )
  // Entering the console with no ?bu= selects the first unit without rewriting
  // the URL: clicking any tab persists it, and browser Back never bounces.
  useEffect(() => {
    if (queryBU || autoId || autoOff || rows.length === 0) return
    setAutoId(rows[0].id)
  }, [queryBU, autoId, autoOff, rows])

  const selected = rows.find((r) => r.id === selectedId) ?? null

  // The unit header shows where it came from and offers the upgrade when the
  // definition has a newer version than the one this unit follows.
  const [specLatest, setSpecLatest] = useState<{ specId: string; latest: number } | null>(null)
  useEffect(() => {
    const specId = selected?.specId
    if (!specId) {
      setSpecLatest(null)
      return
    }
    let live = true
    buApi.spec(specId)
      .then((sp) => { if (live) setSpecLatest({ specId, latest: sp.latest }) })
      .catch(() => { if (live) setSpecLatest(null) })
    return () => { live = false }
  }, [selected?.specId])

  const saveRename = async () => {
    if (!selected) return
    setSavingName(true)
    try {
      await buApi.renameUnit(selected.id, renameValue.trim())
      setRenaming(false)
      setPublishError('')
      lib.reload()
    } catch (err) {
      setPublishError(err instanceof Error ? err.message : String(err))
    } finally {
      setSavingName(false)
    }
  }

  const upgradeUnit = async () => {
    if (!selected || !specLatest) return
    try {
      await buApi.upgradeUnit(selected.id, specLatest.latest)
      setPublishError('')
      lib.reload()
    } catch (err) {
      setPublishError(err instanceof Error ? err.message : String(err))
    }
  }
  const publishedChecks = def.data?.checks ?? []
  const checks = editing ? (draftChecks ?? publishedChecks) : publishedChecks
  const c = counts(checks)
  const boundRoles = new Set((bindings.data ?? []).map((b) => b.role))
  const roleRows = roles.data ?? []
  const go = (q: string) => ctx.navigate(`/business${q}`)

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

  const openBindings = () => {
    const seed: Record<string, string> = {}
    for (const r of roleRows) seed[r.id] = ''
    for (const b of bindings.data ?? []) if (!seed[b.role]) seed[b.role] = b.principal
    setBindingDraft(seed)
    setBindingOpen(true)
  }

  const saveBindings = async () => {
    if (!selectedId) return
    setBindingBusy(true)
    try {
      const rows = Object.entries(bindingDraft)
        .filter(([, principal]) => principal)
        .map(([role, principal]) => ({ role, principal }))
      if (rows.length > 0) await buApi.setBindings(selectedId, rows)
      for (const b of bindings.data ?? []) {
        if (!bindingDraft[b.role] || bindingDraft[b.role] !== b.principal) {
          await buApi.deleteBinding(selectedId, b.role, b.principal)
        }
      }
      setBindingOpen(false)
      bindings.reload()
      roles.reload()
      ctx.toast.success(ctx.t('bu.console.boundSaved'))
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setBindingBusy(false)
    }
  }

  useEffect(() => {
    if (!editing) return
    const timer = window.setTimeout(() => {
      try {
        const parsed = JSON.parse(jsonText) as unknown
        setParseError('')
        void buApi.validateSpec(parsed)
          .then((r) => setDraftChecks(r.checks))
          .catch((err: unknown) => {
            setDraftChecks(null)
            setParseError(err instanceof Error ? err.message : String(err))
          })
      } catch (err) {
        setDraftChecks(null)
        setParseError(err instanceof Error ? err.message : String(err))
      }
    }, 600)
    return () => window.clearTimeout(timer)
  }, [jsonText, editing])

  const startEdit = async () => {
    if (!selectedId) return
    try {
      // The draft wins: editing the published version while an unsaved draft
      // exists would silently throw that draft away.
      const current = await buApi.businessDraft(selectedId).catch(() => ({ draft: null }))
      let spec: unknown = current?.draft?.spec
      if (!spec) {
        const bundle = (await buApi.exportBundle(selectedId)) as { version?: { spec?: unknown } }
        spec = bundle?.version?.spec
      }
      if (!spec) {
        spec = {
          business_unit: {
            id: selectedId, name: selected?.name ?? selectedId, version: '0.0.1',
            description: '', parameters: [], roles: [], assets: [], workflows: [],
          },
        }
      }
      const text = JSON.stringify(spec, null, 2)
      setJsonText(text)
      setOriginalJson(text)
      setDraftChecks(null)
      setParseError('')
      setEditing(true)
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    }
  }

  // Every form edits the same JSON text: one patch in, one serialized document
  // out. Nothing else in the page has to know how a field is stored.
  const applyDoc = (next: SpecDoc) => {
    setJsonText(stringifySpec(next))
    if (!editing) setEditing(true)
    setParseError('')
  }

  const saveSpec = async () => {
    if (!selectedId) return
    let parsed: unknown
    try {
      parsed = JSON.parse(jsonText)
    } catch (err) {
      setParseError(err instanceof Error ? err.message : String(err))
      return
    }
    setSaving(true)
    try {
      await buApi.saveDraft(selectedId, parsed)
      setOriginalJson(jsonText)
      draftRes.reload()
      ctx.toast.success(ctx.t('bu.console.draftSaved'))
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const publishDraft = async () => {
    if (!selectedId) return
    setPublishError('')
    try {
      await buApi.activate(selectedId)
      ctx.toast.success(ctx.t('bu.console.published'))
      lib.reload()
      def.reload()
      draftRes.reload()
      bindings.reload()
      versions.reload()
      setEditing(false)
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err)
      setPublishError(message)
      ctx.toast.error(message)
    }
  }

  const restoreUnit = async (id: string) => {
    try {
      await buApi.action(id, 'restore')
      ctx.toast.success(ctx.t('bu.console.more.restore'))
      lib.reload()
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    }
  }

  const runLifecycle = async (action: 'pause' | 'resume' | 'disable' | 'activate' | 'close' | 'archive' | 'delete') => {
    if (!selectedId) return
    if (action === 'disable' && !window.confirm(ctx.t('bu.console.more.freezeConfirm'))) return
    if (action === 'delete' && !window.confirm(ctx.t('bu.console.more.deleteConfirm'))) return
    try {
      await buApi.action(selectedId, action)
      setMoreOpen(false)
      ctx.toast.success(ctx.t(`bu.console.more.${action === 'disable' ? 'freeze' : action === 'activate' ? 'enable' : action}`))
      if (action === 'delete') {
        go('')
      }
      lib.reload()
      def.reload()
      bindings.reload()
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    }
  }

  const exportUnit = async () => {
    const id = selectedId
    if (!id) return
    try {
      const bundle = await buApi.exportBundle(id)
      const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: 'application/json' })
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = `${id}.json`
      link.click()
      URL.revokeObjectURL(url)
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    }
  }

  const dirty = editing && jsonText !== originalJson
  const leaveEdit = () => {
    if (dirty && !window.confirm(ctx.t('bu.console.discardConfirm'))) return
    setEditing(false)
  }
  const confirmPublish = () => {
    if (!window.confirm(ctx.t('bu.console.publishConfirm'))) return
    void publishSpec()
  }

  useEffect(() => {
    if (!dirty) return
    const onUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', onUnload)
    return () => window.removeEventListener('beforeunload', onUnload)
  }, [dirty])

  const publishSpec = async () => {
    if (!selectedId || parseError || (draftChecks ?? []).some((c) => c.level === 'block')) return
    setSaving(true)
    try {
      await buApi.action(selectedId, 'activate')
      ctx.toast.success(ctx.t('bu.console.published'))
      setEditing(false)
      lib.reload()
      def.reload()
      versions.reload()
    } catch (err) {
      ctx.toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const stateBadge = (state: string) => (
    <Badge variant={variantOf(state)}>{ctx.t(statusLabelKey(state))}</Badge>
  )

  const checkCell = (row: BuRow) => {
    if (row.pass < 0) return <span className="text-muted-foreground">—</span>
    return (
      <div className="flex items-center gap-2">
        <span className="h-1 w-14 overflow-hidden rounded-full bg-muted">
          <span
            className={row.block > 0 ? 'block h-full bg-danger' : 'block h-full bg-success'}
            style={{ width: `${row.total ? Math.round((row.pass / row.total) * 100) : 0}%` }}
          />
        </span>
        <span className={row.block > 0 ? 'text-xs text-danger' : 'text-xs'}>
          {checkSummary(row.pass, row.total, row.block, row.warn)}
        </span>
      </div>
    )
  }

  const list = (
    <div className="flex h-full min-h-0 flex-col">
      <div className="border-b p-3">
        <div className="mb-2 flex items-baseline justify-between">
          <span className="text-sm font-semibold">{ctx.t('bu.console.title')}</span>
          <span className="text-xs text-muted-foreground">{ctx.t('bu.console.units', { count: rows.length })}</span>
        </div>
        <Input
          value={query}
          onChange={(e: { target: { value: string } }) => setQuery(e.target.value)}
          placeholder={ctx.t('bu.console.search')}
          className="h-8 text-sm"
          data-library-query=""
        />
        <div className="mt-2 flex flex-wrap gap-1">
          {(['all', 'active', 'draft', 'paused', 'deleted'] as const).map((f) => (
            <button
              key={f}
              type="button"
              onClick={() => setFilter(f)}
              data-bu-filter={f}
              className={`rounded-full border px-2 py-0.5 text-xs ${filter === f ? 'border-primary bg-primary-weak text-primary' : 'text-muted-foreground'}`}
            >
              {ctx.t(`bu.console.filter.${f}`)}
            </button>
          ))}
        </div>
        <select
          data-bu-check-window=""
          value={checkWindow}
          onChange={(e) => setCheckWindow(e.target.value as typeof checkWindow)}
          className="mt-2 h-7 w-full rounded-md border bg-background px-2 text-xs text-muted-foreground"
        >
          <option value="all">{ctx.t('bu.console.checkWindow')} · {ctx.t('bu.console.windowAll')}</option>
          <option value="today">{ctx.t('bu.console.checkWindow')} · {ctx.t('bu.console.windowToday')}</option>
          <option value="7d">{ctx.t('bu.console.checkWindow')} · {ctx.t('bu.console.window7d')}</option>
        </select>
        <div className="mt-2 flex gap-1">
          <Button size="sm" data-bu-new="" className="flex-1" onClick={() => setImportMode('new')}>{ctx.t('bu.console.new')}</Button>
          <Button size="sm" variant="outline" data-bu-import="" className="flex-1" onClick={() => setImportMode('import')}>{ctx.t('bu.console.import')}</Button>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {lib.loading && rows.length === 0
          ? [0, 1, 2, 3, 4].map((i) => <Skeleton key={i} className="mb-2 h-12 w-full" />)
          : visible.map((row) => (
            <div key={row.id} className="flex items-center gap-1">
            <button
              type="button"
              data-bu-list-row=""
              data-bu-row=""
              data-bu-id={row.id}
              data-selected={row.id === selectedId ? 'true' : 'false'}
              onClick={() => { if (!row.deletedAt) go(`?bu=${encodeURIComponent(row.id)}`) }}
              className={`flex min-w-0 flex-1 items-center gap-2 rounded-md border-l-2 px-2 py-2 text-left ${row.id === selectedId ? 'border-primary bg-primary-weak' : 'border-transparent hover:bg-accent/40'}`}
            >
              <span className="grid h-6 w-6 shrink-0 place-items-center rounded-md bg-muted text-xs font-semibold">
                {(row.name || row.id).slice(0, 1)}
              </span>
              <span className="min-w-0 flex-1">
                <span className="flex items-center gap-1.5">
                  <span className="truncate text-sm font-medium">{row.name}</span>
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${statusTone(row.state) === 'success' ? 'bg-success' : statusTone(row.state) === 'warning' ? 'bg-warning' : 'bg-muted-foreground/50'}`} />
                </span>
                <span className="mt-0.5 block truncate text-xs text-muted-foreground">
                  {row.version} · {ctx.t('bu.console.instances', { count: row.instances < 0 ? '—' : row.instances })}
                </span>
              </span>
              <span className="shrink-0 text-xs text-muted-foreground">
                {row.pass < 0 ? '—' : `${row.pass}/${row.total}`}
              </span>
            </button>
            {row.deletedAt && (
              <button
                type="button"
                data-bu-restore={row.id}
                onClick={() => void restoreUnit(row.id)}
                className="shrink-0 rounded px-1 text-xs font-medium text-primary"
              >
                {ctx.t('bu.console.more.restore')}
              </button>
            )}
            </div>
          ))}
        {!lib.loading && visible.length === 0 && (
          <div className="p-3 text-xs text-muted-foreground">{ctx.t('bu.console.noMatch')}</div>
        )}
      </div>
      <div className="border-t p-2 text-xs">
        <button
          type="button"
          data-bu-mine="inbox"
          onClick={() => ctx.navigate('/agent?panel=business.tasks')}
          className="flex w-full items-center justify-between rounded-md px-2 py-1 hover:bg-accent/40"
        >
          <span>{ctx.t('bu.console.myInbox')}</span>
          <b data-bu-mine-count="inbox">{inboxCount}</b>
        </button>
        <button
          type="button"
          data-bu-mine="tasks"
          onClick={() => ctx.navigate('/agent?panel=business.tasks')}
          className="flex w-full items-center justify-between rounded-md px-2 py-1 hover:bg-accent/40"
        >
          <span>{ctx.t('bu.console.myTasks')}</span>
          <b data-bu-mine-count="tasks">{taskCount}</b>
        </button>
      </div>
    </div>
  )

  const library = (
    <div data-bu-face="library" className="flex flex-col gap-3 p-4">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">
            {ctx.t('bu.console.title')} <span className="text-sm font-medium text-muted-foreground">{rows.length}</span>
          </h1>
          <p className="mt-1 text-sm text-muted-foreground">{ctx.t('bu.console.subtitle')}</p>
        </div>
      </div>
      <div className="flex items-center gap-1 border-b">
        {(['units', 'specs'] as const).map((tab) => (
          <button
            key={tab}
            type="button"
            data-bu-libtab={tab}
            onClick={() => setLibTab(tab)}
            className={`px-3 py-2 text-sm ${libTab === tab ? 'border-b-2 border-primary font-semibold' : 'text-muted-foreground'}`}
          >
            {tab === 'units' ? ctx.t('bu.console.title') : ctx.t('bu.spec.title')}
          </button>
        ))}
      </div>
      {libTab === 'specs' ? (
        <SpecLibrary ctx={ctx} onOpenUnit={(id) => go(`?bu=${encodeURIComponent(id)}`)} />
      ) : (
        <>
      {lib.error && (
        <div className="rounded-md border border-danger/40 p-3 text-sm text-danger">
          {ctx.t('bu.console.error')}：{lib.error}
        </div>
      )}
      {!lib.loading && rows.length === 0 && !lib.error && (
        <>
          <EmptyState
            title={ctx.t('bu.console.empty.title')}
            description={ctx.t('bu.console.empty.body')}
            action={(
              <div className="flex gap-2">
                <Button data-empty-import="" size="sm" onClick={() => setImportMode('import')}>{ctx.t('bu.console.import')}</Button>
                <Button data-empty-new="" variant="outline" size="sm" onClick={() => setImportMode('new')}>{ctx.t('bu.console.new')}</Button>
              </div>
            )}
          />
          <TemplateCards ctx={ctx} onInstalled={(id) => { lib.reload(); go(`?bu=${encodeURIComponent(id)}`) }} />
        </>
      )}
      {rows.length > 0 && (
        <Card className="overflow-hidden">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{ctx.t('bu.console.col.unit')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.version')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.state')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.checks')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.tasks')}</TableHead>
                <TableHead>{ctx.t('bu.console.colTransitions')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.instances')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.changed')}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {visible.map((row) => (
                <TableRow
                  key={row.id}
                  data-bu-row=""
                  data-bu-id={row.id}
                  data-selected={row.id === selectedId ? 'true' : 'false'}
                  className="cursor-pointer"
                  onClick={() => { if (!row.deletedAt) go(`?bu=${encodeURIComponent(row.id)}`) }}
                >
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <span className="font-medium">{row.name}</span>
                      {row.deletedAt && <Badge variant="secondary">{ctx.t('bu.console.deletedBadge')}</Badge>}
                    </div>
                    <div className="font-mono text-xs text-muted-foreground">{row.id}</div>
                  </TableCell>
                  <TableCell className="font-mono text-xs">{row.version}</TableCell>
                  <TableCell>{stateBadge(row.state)}</TableCell>
                  <TableCell>{checkCell(row)}</TableCell>
                  <TableCell className="font-mono text-xs">{row.tasks < 0 ? '—' : row.tasks}</TableCell>
                  <TableCell className="font-mono text-xs">{row.transitions < 0 ? '—' : row.transitions}</TableCell>
                  <TableCell className="font-mono text-xs">{row.instances < 0 ? '—' : row.instances}</TableCell>
                  <TableCell>
                    <div className="text-xs">{row.changedAt}</div>
                    <div className="text-xs text-muted-foreground">{row.changedBy}</div>
                  </TableCell>
                  <TableCell>
                    {row.deletedAt ? (
                      <button
                        type="button"
                        data-bu-restore={row.id}
                        onClick={(e) => { e.stopPropagation(); void restoreUnit(row.id) }}
                        className="text-xs font-medium text-primary"
                      >
                        {ctx.t('bu.console.more.restore')}
                      </button>
                    ) : (
                      <span className="text-xs font-medium text-primary">{ctx.t('bu.console.open')}</span>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
      <p className="text-xs text-muted-foreground">{ctx.t('bu.console.footnote')}</p>
        </>
      )}
    </div>
  )

  const taskVariant = (state: string) =>
    state === 'completed' ? 'success' : state === 'blocked' || state === 'failed' ? 'danger' : state === 'in_progress' ? 'default' : 'secondary'

  const tasksView = taskId ? (
    <TaskDetail
      ctx={ctx}
      taskId={taskId}
      buId={selectedId || undefined}
      onBack={() => go(selectedId ? `?bu=${encodeURIComponent(selectedId)}&view=tasks` : '?view=tasks')}
      onChanged={() => { taskList.reload(); runs.reload() }}
    />
  ) : (
    <div data-bu-tasks-table="" className="flex flex-col gap-3">
      <div className="flex items-baseline justify-between">
        <h2 className="text-lg font-semibold">{ctx.t('bu.console.tasks')}</h2>
        <span className="text-xs text-muted-foreground">{ctx.t('bu.console.tasksScope', { count: taskList.data?.total ?? 0 })}</span>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <select
          data-task-filter="bu"
          value={taskBU}
          onChange={(e) => applyTaskFilter({ bu: e.target.value })}
          className="h-8 rounded-md border bg-background px-2 text-xs"
        >
          <option value="">{ctx.t('bu.console.filterAllBU')}</option>
          {rows.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
        </select>
        <select
          data-task-filter="state"
          value={taskState}
          onChange={(e) => applyTaskFilter({ state: e.target.value })}
          className="h-8 rounded-md border bg-background px-2 text-xs"
        >
          <option value="">{ctx.t('bu.console.filterAllState')}</option>
          {['ready', 'in_progress', 'pending', 'assigned', 'awaiting_human', 'awaiting_review', 'completed'].map((state) => (
            <option key={state} value={state}>{ctx.t(`bu.taskState.${state}`)}</option>
          ))}
        </select>
        <select
          data-task-filter="assignee"
          value={taskAssignee}
          onChange={(e) => applyTaskFilter({ assignee: e.target.value })}
          className="h-8 rounded-md border bg-background px-2 text-xs"
        >
          <option value="">{ctx.t('bu.console.filterAllAssignee')}</option>
          <option value={`u:${ctx.userId}`}>{ctx.t('bu.console.filterMe')}</option>
        </select>
        <label className="flex items-center gap-1 text-xs text-muted-foreground">
          <input
            data-task-filter="overdue"
            type="checkbox"
            checked={taskOverdue}
            onChange={(e) => applyTaskFilter({ overdue: e.target.checked })}
          />
          {ctx.t('bu.console.onlyOverdue')}
        </label>
        <input
          data-task-filter="q"
          defaultValue={taskQuery}
          key={taskQuery}
          onKeyDown={(e) => {
            if (e.key === 'Enter') applyTaskFilter({ q: e.currentTarget.value })
          }}
          placeholder={ctx.t('bu.console.searchTasks')}
          className="h-8 w-56 rounded-md border bg-background px-2 text-xs"
        />
      </div>
      {taskList.error && <div className="rounded-md border border-danger/40 p-3 text-sm text-danger">{taskList.error}</div>}
      <Card className="overflow-x-auto">
        <Table className="min-w-[760px]">
          <TableHeader>
            <TableRow>
              <TableHead>{ctx.t('bu.console.design.task')}</TableHead>
              <TableHead>{ctx.t('bu.console.col.unit')}</TableHead>
              <TableHead>{ctx.t('bu.console.design.role')}</TableHead>
              <TableHead>{ctx.t('bu.console.col.state')}</TableHead>
              <TableHead>{ctx.t('bu.console.col.assignee')}</TableHead>
              <TableHead>{ctx.t('bu.task.lastActivity')}</TableHead>
              <TableHead>{ctx.t('bu.console.col.updated')}</TableHead>
              <TableHead>{ctx.t('bu.console.action')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(taskList.data?.rows ?? []).map((t) => (
              <TableRow
                key={t.task_id}
                data-task-key={t.key}
                data-task-id={t.task_id}
                data-task-state={t.state}
                className="cursor-pointer"
                onClick={() => go(`?bu=${encodeURIComponent(t.bu_id)}&view=tasks&task=${encodeURIComponent(t.task_id)}`)}
              >
                <TableCell style={{ borderLeft: '3px solid', borderLeftColor: t.state === 'blocked' || t.state === 'failed' ? 'var(--danger, #b42318)' : t.state === 'awaiting_review' ? 'var(--warning, #9a5b00)' : t.state === 'completed' ? 'var(--muted-foreground, #8a919c)' : 'var(--primary, #165dfc)' }}>
                  <div className="text-sm">{labelOf(t.title, t.key)}</div>
                  <div className="font-mono text-xs text-muted-foreground">{t.key}</div>
                </TableCell>
                <TableCell className="text-xs">{t.bu_name}</TableCell>
                <TableCell className="text-xs">{t.role || '—'}</TableCell>
                <TableCell><Badge variant={t.stalled ? 'danger' : taskVariant(t.state)}>{ctx.t(taskStateLabel(t.state, t.stalled))}</Badge></TableCell>
                <TableCell className="text-xs">{t.assignee ? t.assignee.replace(/^u:/, '').slice(0, 8) : '—'}</TableCell>
                <TableCell className="text-xs" data-task-last-activity={t.last_activity_at || undefined}>
                  {t.last_activity_at ? timeText(t.last_activity_at, new Date()) : ''}
                </TableCell>
                <TableCell className="text-xs">{t.updated_at?.slice(0, 16).replace('T', ' ') ?? '—'}</TableCell>
                <TableCell>
                  <span data-task-action-hint="" className="text-xs font-medium text-primary">
                    {t.state === 'ready' ? ctx.t('bu.console.actionClaim') : ctx.t('bu.console.actionOpen')}
                  </span>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span data-task-page-info="">
          {ctx.t('bu.console.pageInfo', {
            from: taskList.data?.total ? taskPage * 50 + 1 : 0,
            to: Math.min((taskPage + 1) * 50, taskList.data?.total ?? 0),
            total: taskList.data?.total ?? 0,
          })}
        </span>
        <span className="flex gap-2">
          <button type="button" data-task-page="prev" disabled={taskPage === 0} onClick={() => applyTaskFilter({ page: Math.max(0, taskPage - 1) })}>
            {ctx.t('bu.console.prevPage')}
          </button>
          <button type="button" data-task-page="next" disabled={(taskPage + 1) * 50 >= (taskList.data?.total ?? 0)} onClick={() => applyTaskFilter({ page: taskPage + 1 })}>
            {ctx.t('bu.console.nextPage')}
          </button>
        </span>
      </div>
    </div>
  )

  const designChecks = editing ? (draftChecks ?? []) : checks
  const blocking = Boolean(parseError) || (editing && draftChecks === null) || designChecks.some((c) => c.level === 'block')
  const versionRows = versions.data ?? []
  const draftSpec = (draftRes.data?.draft?.spec ?? null) as ApiSpec | null
  const publishedSpec = def.data?.spec ?? null
  const parsedDraft = useMemo(() => parseSpec(jsonText), [jsonText])
  const liveSpec: ApiSpec | null = editing
    ? (parsedDraft.doc as unknown as ApiSpec | null)
    : (draftSpec ?? publishedSpec)
  const liveDoc: SpecDoc | null = editing
    ? parsedDraft.doc
    : ((liveSpec as unknown as SpecDoc | null) ?? null)
  const content = useMemo(() => toContent(liveSpec ?? undefined), [liveSpec])
  const liveDef = useMemo(() => toDefinition(liveSpec ?? undefined), [liveSpec])
  const hasDraft = Boolean(draftSpec && publishedSpec && !sameSpec(draftSpec, publishedSpec))
  const missingRoles = content.roles.filter((r) => r.referenced && !boundRoles.has(r.id))
  const publishBlocked = c.block > 0 || missingRoles.length > 0
  const publishReason = c.block > 0
    ? ctx.t('bu.console.publishBlocked')
    : missingRoles.length > 0
      ? ctx.t('bu.console.publishMissing', { roles: missingRoles.map((r) => r.name).join('、') })
      : ctx.t('bu.console.publishHint')
  const wfParam = ctx.query.wf ?? ''
  const wfIndex = content.workflows.findIndex((w) => w.id === wfParam)
  const activeIndex = wfIndex >= 0 ? wfIndex : 0
  const activeWorkflow = content.workflows[activeIndex]
  const wfSpec = liveDoc?.business_unit?.workflows?.[activeIndex]
  const wfTasks = wfSpec?.tasks ?? []
  const wfTransitions = wfSpec?.transitions ?? []
  const assetIDs = liveDoc ? [...new Set(listAssets(liveDoc.business_unit).map((r) => r.value.id))] : []
  // Required = read by some task and written by none: without an address the
  // run has nothing to start from.
  const bindableAssets: BindableAsset[] = (() => {
    const doc = liveDoc?.business_unit
    if (!doc) return []
    const read = new Set<string>()
    const written = new Set<string>()
    for (const w of doc.workflows ?? []) {
      for (const t of w.tasks ?? []) {
        for (const r of t.reads ?? []) if (r.required !== false) read.add(r.asset)
        for (const x of t.writes ?? []) written.add(x.asset)
      }
    }
    // Only unit-scope assets are bound here. A workflow-scope input is supplied
    // when the run starts; task-scope assets never leave their task.
    return listAssets(doc)
      .filter((row) => (row.scope ?? 'unit') === 'unit')
      .map((row) => ({
        id: row.value.id,
        name: row.value.name ?? row.value.id,
        description: row.value.description,
        kind: row.value.kind,
        required: read.has(row.value.id) && !written.has(row.value.id),
      }))
  })()
  const roleIDs = liveDoc ? listRoles(liveDoc.business_unit).map((r) => r.value.id) : []
  const scopeKey = wfSpec?.id ?? ''
  // The graph is per workflow: drop the table's `wf/` prefix so a block reads
  // `R1 采集需求` instead of `prd_delivery/R1 采集需求`.
  const graphKey = (k: string) => (scopeKey && k.startsWith(`${scopeKey}/`) ? k.slice(scopeKey.length + 1) : k)
  const scopedTasks = liveDef.tasks.filter((t) => !scopeKey || t.key === scopeKey || t.key.startsWith(`${scopeKey}/`))
  const scopedTransitions = liveDef.transitions.filter((t) => !scopeKey || t.from === scopeKey || t.from.startsWith(`${scopeKey}/`))
  const checkGroups = (() => {
    const order = ['结构', '容器', '流程', '调用', '其它']
    const map = new Map<string, CheckRow[]>()
    for (const check of checks) {
      const group = check.group || '其它'
      map.set(group, [...(map.get(group) ?? []), check])
    }
    return [...map.entries()].sort((a, b) => order.indexOf(a[0]) - order.indexOf(b[0]))
  })()

  const editor = (
    <div className="grid gap-3 lg:grid-cols-[minmax(0,1fr)_320px]">
      <textarea
        data-bu-editor=""
        spellCheck={false}
        value={jsonText}
        onChange={(e: { target: { value: string } }) => setJsonText(e.target.value)}
        onKeyDown={(e) => {
          const mod = e.metaKey || e.ctrlKey
          if (mod && e.key.toLowerCase() === 's') {
            e.preventDefault()
            void saveSpec()
          }
          if (mod && e.key === 'Enter' && !blocking) {
            e.preventDefault()
            confirmPublish()
          }
        }}
        className="h-[60vh] w-full resize-none rounded-md border bg-[#0f141b] p-3 font-mono text-xs leading-5 text-[#d7e0ea] outline-none"
      />
      <div className="flex flex-col gap-2 rounded-md border p-3">
        <div className="flex items-center gap-2 text-sm font-semibold">
          {ctx.t('bu.console.validate')}
          <Badge variant={blocking ? 'danger' : 'success'}>
            {designChecks.filter((x) => x.level === 'pass').length}/{designChecks.length || '—'}
          </Badge>
        </div>
        {parseError && <div className="text-xs text-danger">JSON: {parseError}</div>}
        {!parseError && designChecks.length === 0 && (
          <div className="text-xs text-muted-foreground">{ctx.t('bu.console.validating')}</div>
        )}
        {designChecks.filter((x) => x.level !== 'pass').map((x) => (
          <div key={x.id} className="border-b border-dashed pb-2 text-xs last:border-0">
            <div className={x.level === 'block' ? 'font-medium text-danger' : 'font-medium text-warning'}>{x.id} {x.title}</div>
            <div className="text-muted-foreground">{x.detail}</div>
            {x.hint && <div className="mt-1 text-primary">{ctx.t('bu.console.hint')} → {x.hint}</div>}
          </div>
        ))}
        {!blocking && designChecks.length > 0 && (
          <div className="text-xs text-success">{ctx.t('bu.console.readyToPublish')}</div>
        )}
      </div>
    </div>
  )

  const designView = selected && (
    <div data-bu-face="definition" className="flex flex-col gap-3 p-4">
      {content.workflows.length > 0 && (
        <div data-bu-workflow-bar="" className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">{ctx.t('bu.console.content.workflowSelect')}</span>
          <select
            data-bu-workflow=""
            value={activeWorkflow?.id ?? ''}
            onChange={(e) => go(`?bu=${encodeURIComponent(selected.id)}&view=design&wf=${encodeURIComponent(e.target.value)}`)}
            className="h-8 min-w-56 rounded-md border bg-background px-2 text-xs"
          >
            {content.workflows.map((wf) => (
              <option key={wf.id} value={wf.id}>
                {wf.name} · {wf.tasks} {ctx.t('bu.console.content.tasksUnit')} / {wf.transitions} {ctx.t('bu.console.content.transitionsUnit')}
              </option>
            ))}
          </select>
          <span className="text-xs text-muted-foreground">{ctx.t('bu.console.content.workflowScopeHint')}</span>
        </div>
      )}
      <div className="flex flex-wrap gap-1 border-b">
        {([
          ['tasks', wfTasks.length],
          ['transitions', wfTransitions.length],
          ['projection', 0],
          ['checks', checks.length],
          ['versions', versionRows.length],
        ] as const).map(([key, count]) => (
          <button
            key={key}
            type="button"
            onClick={() => setDesignTab(key)}
            data-bu-design-tab={key}
            className={`flex items-center gap-1 px-3 py-2 text-sm ${designTab === key ? 'border-b-2 border-primary font-semibold' : 'text-muted-foreground'}`}
          >
            {ctx.t(`bu.console.design.${key}`)}
            {count > 0 && <span className="rounded-full bg-muted px-1.5 text-xs">{count}</span>}
          </button>
        ))}
        {editing && (designTab === 'tasks' || designTab === 'transitions') && (
          <Button
            size="sm"
            variant="outline"
            className="my-1 ml-auto"
            data-bu-add-row=""
            onClick={() => { if (designTab === 'tasks') setTaskOpen(-1); else setTransitionOpen(-1) }}
          >
            {designTab === 'tasks' ? ctx.t('bu.console.task.add') : ctx.t('bu.console.transition.add')}
          </Button>
        )}
      </div>
      {designTab === 'tasks' && (
        <Card className="overflow-hidden">
          <Table>
            <TableHeader><TableRow>
              <TableHead>{ctx.t('bu.console.design.task')}</TableHead>
              <TableHead>{ctx.t('bu.console.form.preset')}</TableHead>
              <TableHead>{ctx.t('bu.console.design.role')}</TableHead>
              <TableHead>{ctx.t('bu.console.form.reads')} / {ctx.t('bu.console.form.writes')}</TableHead>
              <TableHead />
            </TableRow></TableHeader>
            <TableBody>
              {wfTasks.map((t, index) => (
                <TableRow
                  key={t.id}
                  data-bu-task-row={t.id}
                  className="cursor-pointer"
                  onClick={() => { if (!editing) void startEdit(); setTaskOpen(index) }}
                >
                  <TableCell>
                    <div className="text-sm">{labelOf(t.title, t.id)}</div>
                    <div className="font-mono text-xs text-muted-foreground">{t.id}</div>
                  </TableCell>
                  <TableCell className="text-xs">{t.preset ?? 'execute'}</TableCell>
                  <TableCell className="text-xs">{(t.grant ?? '').replace(/^role:/, '')}</TableCell>
                  <TableCell className="font-mono text-xs">
                    {(t.reads ?? []).map((r) => r.asset).join(', ') || '—'} / {(t.writes ?? []).map((w) => w.asset).join(', ') || '—'}
                  </TableCell>
                  <TableCell className="text-right">
                    <Button variant="ghost" size="sm" data-row-edit="" onClick={(event: { stopPropagation: () => void }) => { event.stopPropagation(); if (!editing) void startEdit(); setTaskOpen(index) }}>
                      {ctx.t('bu.console.form.edit')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
      {designTab === 'transitions' && (
        <Card className="overflow-hidden">
          <Table>
            <TableHeader><TableRow>
              <TableHead>#</TableHead>
              <TableHead>{ctx.t('bu.console.form.eventType')}</TableHead>
              <TableHead>{ctx.t('bu.console.form.eventNode')}</TableHead>
              <TableHead>{ctx.t('bu.console.form.eventOutcome')}</TableHead>
              <TableHead>{ctx.t('bu.console.form.activate')}</TableHead>
              <TableHead />
            </TableRow></TableHeader>
            <TableBody>
              {wfTransitions.map((t, index) => (
                <TableRow
                  key={t.id}
                  data-bu-transition-row={t.id}
                  className="cursor-pointer"
                  onClick={() => { if (!editing) void startEdit(); setTransitionOpen(index) }}
                >
                  <TableCell className="font-mono text-xs">{t.id}</TableCell>
                  <TableCell className="font-mono text-xs">{t.on?.type ?? ''}</TableCell>
                  <TableCell className="text-xs">{t.on?.node ? taskLabel(wfTasks, t.on.node) : '—'}</TableCell>
                  <TableCell className="font-mono text-xs">{t.on?.outcome ?? '—'}</TableCell>
                  <TableCell className="text-xs">{taskLabel(wfTasks, t.activate)}</TableCell>
                  <TableCell className="text-right">
                    <Button variant="ghost" size="sm" data-row-edit="" onClick={(event: { stopPropagation: () => void }) => { event.stopPropagation(); if (!editing) void startEdit(); setTransitionOpen(index) }}>
                      {ctx.t('bu.console.form.edit')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
      {designTab === 'checks' && (
        <Card className="p-3">
          {checks.length === 0 ? <div className="text-xs text-muted-foreground">{ctx.t('bu.console.noChecks')}</div> : checkGroups.map(([group, groupChecks]) => (
            <div key={group} data-check-group={group} className="mb-2 last:mb-0">
              <div className="flex items-center gap-2 text-sm font-semibold">
                {group}
                <span className="text-xs font-normal text-muted-foreground">
                  {groupChecks.filter((c) => c.level === 'pass').length}/{groupChecks.length}
                </span>
              </div>
              {groupChecks.map((x) => (
                <div key={x.id} className="border-b border-dashed py-2 text-xs last:border-0">
                  <div className="font-medium">{x.id} {x.title} <Badge variant={x.level === 'block' ? 'danger' : x.level === 'warn' ? 'warning' : 'success'}>{x.level}</Badge></div>
                  <div className="text-muted-foreground">{x.detail}</div>
                  {x.hint && <div className="mt-1 text-primary">{ctx.t('bu.console.hint')} → {x.hint}</div>}
                </div>
              ))}
            </div>
          ))}
        </Card>
      )}
      {designTab === 'versions' && (
        <div className="flex flex-col gap-3">
          <Card className="overflow-hidden">
            <Table>
              <TableHeader><TableRow><TableHead>#</TableHead><TableHead>{ctx.t('bu.console.design.version')}</TableHead><TableHead>{ctx.t('bu.console.design.publishedBy')}</TableHead><TableHead>{ctx.t('bu.console.design.publishedAt')}</TableHead></TableRow></TableHeader>
              <TableBody>
                {versionRows.map((v) => (
                  <TableRow key={v.id}>
                    <TableCell className="font-mono text-xs">{v.number}</TableCell>
                    <TableCell className="font-mono text-xs">{v.version}</TableCell>
                    <TableCell className="text-xs">{v.published_by ?? '—'}</TableCell>
                    <TableCell className="text-xs">{v.created_at ?? '—'}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
          {diff.data && (
            <Card className="p-3" data-bu-diff="">
              <div className="text-sm font-semibold">{ctx.t('bu.console.diffTitle')}</div>
              <div className="mt-1 text-xs text-muted-foreground">
                +{diff.data.diff.added.length} · −{diff.data.diff.removed.length} · ~{diff.data.diff.changed.length}
              </div>
              <div className="mt-2 flex flex-col gap-1 text-xs">
                {diff.data.diff.added.slice(0, 5).map((id) => <div key={`a-${id}`} className="text-success">+ {id}</div>)}
                {diff.data.diff.removed.slice(0, 5).map((id) => <div key={`r-${id}`} className="text-danger">− {id}</div>)}
                {diff.data.diff.changed.slice(0, 5).map((c) => (
                  <div key={`c-${c.kind}-${c.id}`} className="text-muted-foreground">~ {c.kind} {c.id} · {c.fields}</div>
                ))}
              </div>
            </Card>
          )}
        </div>
      )}
      {designTab === 'projection' && (
        <ProjectionGraph
          ctx={ctx}
          tasks={scopedTasks.map((t) => ({ key: graphKey(t.key), title: t.title, role: t.role }))}
          transitions={scopedTransitions.map((t) => ({
            id: t.id, from: graphKey(t.from), to: t.to === '$end' ? '$end' : graphKey(t.to),
          }))}
          workflow={activeWorkflow?.id ?? ''}
          workflowName={activeWorkflow?.name ?? activeWorkflow?.id ?? ''}
        />
      )}
      {editing && liveDoc && taskOpen !== null && (
        <TaskForm
          key={`task:${activeIndex}:${taskOpen}`}
          ctx={ctx}
          open
          value={taskOpen >= 0 ? wfTasks[taskOpen] : blankTask(wfTasks, roleIDs)}
          isNew={taskOpen < 0}
          assets={assetIDs}
          roles={roleIDs}
          onClose={() => setTaskOpen(null)}
          onSave={(value) => {
            applyDoc(taskOpen >= 0 ? updateTask(liveDoc, { wfIndex: activeIndex, taskIndex: taskOpen }, value) : addTask(liveDoc, activeIndex, value))
            setTaskOpen(null)
          }}
          onDelete={taskOpen >= 0 ? () => {
            if (!window.confirm(ctx.t('bu.console.form.deleteConfirm', { what: wfTasks[taskOpen]?.id ?? '' }))) return
            applyDoc(removeTask(liveDoc, { wfIndex: activeIndex, taskIndex: taskOpen }))
            setTaskOpen(null)
          } : undefined}
        />
      )}
      {editing && liveDoc && transitionOpen !== null && (
        <TransitionForm
          key={`tr:${activeIndex}:${transitionOpen}`}
          ctx={ctx}
          open
          value={transitionOpen >= 0 ? wfTransitions[transitionOpen] : blankTransition(wfTransitions, wfTasks)}
          isNew={transitionOpen < 0}
          tasks={wfTasks.map((t) => t.id)}
          onClose={() => setTransitionOpen(null)}
          onSave={(value) => {
            applyDoc(transitionOpen >= 0 ? updateTransition(liveDoc, { wfIndex: activeIndex, transitionIndex: transitionOpen }, value) : addTransition(liveDoc, activeIndex, value))
            setTransitionOpen(null)
          }}
          onDelete={transitionOpen >= 0 ? () => {
            if (!window.confirm(ctx.t('bu.console.form.deleteConfirm', { what: wfTransitions[transitionOpen]?.id ?? '' }))) return
            applyDoc(removeTransition(liveDoc, { wfIndex: activeIndex, transitionIndex: transitionOpen }))
            setTransitionOpen(null)
          } : undefined}
        />
      )}
    </div>
  )

  const overview = selected && (
    <div data-bu-unit-page="" data-bu-state={selected.state} data-bu-deleted={selected.deletedAt ? 'true' : undefined} className="flex flex-col gap-3 p-4">
      <div className="flex items-start gap-3">
        <div className="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-muted text-base font-semibold">
          {(selected.name || selected.id).slice(0, 1)}
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            {renaming ? (
              <>
                <input
                  data-bu-rename-input=""
                  value={renameValue}
                  onChange={(e) => setRenameValue(e.target.value)}
                  className="h-8 w-56 rounded-md border bg-background px-2 text-sm"
                />
                <Button data-bu-rename-save="" size="sm" disabled={savingName || !renameValue.trim()} onClick={() => void saveRename()}>
                  {ctx.t('bu.unit.renameSave')}
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setRenaming(false)}>{ctx.t('bu.console.cancel')}</Button>
              </>
            ) : (
              <>
                <h1 data-bu-unit-name={selected.id} className="truncate text-xl font-semibold tracking-tight">
                  {selected.name || selected.id}
                </h1>
                <Button
                  data-bu-rename=""
                  size="sm"
                  variant="ghost"
                  onClick={() => { setRenameValue(selected.name || selected.id); setRenaming(true) }}
                >
                  {ctx.t('bu.unit.rename')}
                </Button>
                {stateBadge(selected.state)}
                <span className="font-mono text-xs text-muted-foreground">{selected.version}</span>
              </>
            )}
          </div>
          <div className="mt-1 truncate text-xs text-muted-foreground">
            {selected.id} · {selected.changedAt} · {selected.tasks < 0 ? '—' : `${selected.tasks} / ${selected.transitions}`}
          </div>
          {selected.specId && (
            <div data-bu-spec-line={selected.specId} className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
              <span>{ctx.t('bu.spec.from')} {selected.specId} · #{selected.specNumber}</span>
              {specLatest && specLatest.specId === selected.specId && specLatest.latest > (selected.specNumber ?? 0) && (
                <Button
                  data-bu-upgrade=""
                  size="sm"
                  variant="outline"
                  onClick={() => void upgradeUnit()}
                >
                  {ctx.t('bu.spec.upgradeTo', { version: specLatest.latest })}
                </Button>
              )}
            </div>
          )}
        </div>
        <div className="flex shrink-0 gap-2">
          {selected.state === 'draft' ? (
            <Button
              data-bu-publish=""
              size="sm"
              disabled={publishBlocked}
              title={publishReason}
              onClick={() => void publishDraft()}
            >
              {ctx.t('bu.console.publish')}
            </Button>
          ) : selected.state === 'paused' ? (
            <Button data-bu-resume="" size="sm" onClick={() => void runLifecycle('resume')}>
              {ctx.t('bu.console.more.resume')}
            </Button>
          ) : selected.state === 'disabled' ? (
            <Button data-bu-enable="" size="sm" onClick={() => void runLifecycle('activate')}>
              {ctx.t('bu.console.more.enable')}
            </Button>
          ) : selected.state === 'active' ? (
            <Button
              data-bu-run=""
              size="sm"
              onClick={() => go(`?bu=${encodeURIComponent(selected.id)}&run=1`)}
            >
              {ctx.t('bu.console.run')}
            </Button>
          ) : null}
          <div className="relative">
            <Button data-bu-more="" variant="outline" size="sm" onClick={() => setMoreOpen((open) => !open)}>
              {ctx.t('bu.console.more.label')}
            </Button>
            {moreOpen && (
              <div data-bu-more-menu="" className="absolute right-0 z-20 mt-1 w-40 rounded-md border bg-background p-1 shadow-lg">
                {([
                  ['pause', selected.state === 'active'],
                  ['resume', selected.state === 'paused'],
                  ['freeze', selected.state === 'active' || selected.state === 'paused'],
                  ['enable', selected.state === 'disabled' || selected.state === 'draft'],
                  ['close', selected.state === 'disabled'],
                  ['archive', selected.state === 'closed'],
                  ['delete', !selected.deletedAt],
                ] as const).map(([action, enabled]) => (
                  <button
                    key={action}
                    type="button"
                    data-bu-more-item={action}
                    disabled={!enabled}
                    onClick={() => void runLifecycle(action === 'freeze' ? 'disable' : action === 'enable' ? 'activate' : action)}
                    className={`block w-full rounded px-2 py-1 text-left text-xs ${action === 'delete' ? 'text-danger' : ''} ${enabled ? 'hover:bg-accent' : 'cursor-not-allowed opacity-40'}`}
                  >
                    {ctx.t(`bu.console.more.${action}`)}
                  </button>
                ))}
              </div>
            )}
          </div>
          <Button variant="ghost" size="sm" onClick={() => { setAutoOff(true); setAutoId(''); go('') }}>{ctx.t('bu.console.back')}</Button>
        </div>
      </div>
      {selected.state === 'draft' && publishBlocked && (
        <div data-bu-publish-blocked="" className="rounded-md border border-warning/40 bg-warning/5 p-2 text-xs text-warning">
          {publishReason}
        </div>
      )}
      {publishError && <div data-bu-publish-error="" className="rounded-md border border-danger/40 p-2 text-xs text-danger">{publishError}</div>}
      <div className="flex flex-wrap items-center gap-1 border-b">
        {TABS.map((v) => (
          <button
            key={v}
            type="button"
            onClick={() => go(`?bu=${encodeURIComponent(selected.id)}${v === 'overview' ? '' : `&view=${v}`}`)}
            data-bu-view={v}
            className={`px-3 py-2 text-sm ${view === v ? 'border-b-2 border-primary font-semibold' : 'text-muted-foreground'}`}
          >
            {ctx.t(`bu.console.tab.${v}`)}
          </button>
        ))}
        <div className="ml-auto flex items-center gap-2 pb-1">
          <Button size="sm" variant="outline" data-bu-asset-bindings="" onClick={() => setAssetBindOpen(true)}>{ctx.t('bu.binding.title')}</Button>
          <Button size="sm" variant="ghost" data-bu-export="" onClick={() => void exportUnit()}>{ctx.t('bu.console.export')}</Button>
          {editing ? (
            <>
              <span className="text-xs text-muted-foreground" data-bu-dirty={dirty ? 'true' : 'false'}>
                {dirty ? ctx.t('bu.console.form.unsaved') : ctx.t('bu.console.form.saved')}
              </span>
              <Button size="sm" variant="outline" data-bu-json="" onClick={() => setJsonOpen(true)}>{ctx.t('bu.console.form.json')}</Button>
              <Button size="sm" disabled={saving} data-bu-save="" onClick={() => void saveSpec()}>{ctx.t('bu.console.saveDraft')}</Button>
              <Button size="sm" disabled={saving || blocking} data-bu-publish-version="" onClick={confirmPublish}>{ctx.t('bu.console.publishVersion')}</Button>
              <Button size="sm" variant="ghost" data-bu-cancel-edit="" onClick={leaveEdit}>{ctx.t('bu.console.cancel')}</Button>
            </>
          ) : (
            <Button size="sm" variant="outline" data-bu-edit="" onClick={() => void startEdit()}>{ctx.t('bu.console.edit')}</Button>
          )}
        </div>
      </div>
      {hasDraft && (
        <div data-bu-draft-badge="" className="rounded-md border border-warning/40 bg-warning/5 px-2 py-1 text-xs text-warning">
          {ctx.t('bu.console.draftBadge')}
        </div>
      )}
      {view === 'design' ? designView : view === 'tasks' ? tasksView : view === 'overview' ? (
        <Overview
          ctx={ctx}
          editing={editing}
          numbers={{
            workflows: content.workflows.length,
            parameters: content.parameters.length,
            assets: content.assets.length,
            roles: content.roles.length,
            checks: { pass: c.pass, total: c.total, block: c.block, warn: c.warn },
            bindings: { bound: boundRoles.size, total: Math.max(roleRows.length, content.roles.length) },
            runs: runs.data?.total ?? (runs.data?.rows.length ?? 0),
          }}
          kpis={{
            inRunning: stats.data?.instances_running ?? 0,
            inBlocked: stats.data?.instances_blocked ?? 0,
            ready: stats.data?.tasks_ready ?? 0,
            awaitingHuman: stats.data?.tasks_awaiting_human ?? 0,
            overdue: stats.data?.tasks_overdue ?? 0,
            done7d: stats.data?.tasks_completed_7d ?? 0,
          }}
          runs={{ rows: runs.data?.rows ?? [], total: runs.data?.total ?? 0 }}
          unit={{
            name: liveSpec?.business_unit?.name ?? selected.name,
            version: liveSpec?.business_unit?.version ?? selected.version,
            description: liveSpec?.business_unit?.description ?? '',
          }}
          onOpenBindings={openBindings}
          onOpenTasks={() => go(`?bu=${encodeURIComponent(selected.id)}&view=tasks`)}
          onEditUnit={() => { if (!editing) void startEdit(); setUnitOpen(true) }}
        />
      ) : liveDoc ? (
        <ContentArea
          ctx={ctx}
          tab={view as ContentTab}
          doc={liveDoc}
          onDoc={applyDoc}
          editing={editing}
          onStartEdit={() => void startEdit()}
          boundRoles={boundRoles}
          onOpenBindings={openBindings}
          onOpenWorkflow={(id) => go(`?bu=${encodeURIComponent(selected.id)}&view=design&wf=${encodeURIComponent(id)}`)}
          buId={selected.id}
          dirty={dirty}
          onRenamed={() => draftRes.reload()}
        />
      ) : (
        <div className="p-4 text-xs text-muted-foreground">{ctx.t('bu.console.validating')}</div>
      )}
      <UnitInfoForm
        ctx={ctx}
        open={unitOpen}
        value={{
          id: selected.id,
          name: liveSpec?.business_unit?.name ?? selected.name,
          version: liveSpec?.business_unit?.version ?? selected.version,
          description: liveSpec?.business_unit?.description ?? '',
        }}
        onClose={() => setUnitOpen(false)}
        onSave={(patch) => {
          if (liveDoc) applyDoc(updateUnit(liveDoc, patch))
          setUnitOpen(false)
        }}
      />
      <Dialog open={jsonOpen} onOpenChange={setJsonOpen}>
        <DialogContent data-bu-json-dialog="" className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>{ctx.t('bu.console.form.json')}</DialogTitle>
            <DialogDescription>{ctx.t('bu.console.form.jsonHint')}</DialogDescription>
          </DialogHeader>
          {editor}
        </DialogContent>
      </Dialog>
    </div>
  )

  const distribution = (
    <div data-bu-distribution="" className="flex flex-col gap-3 p-3">
      <Card>
        <CardHeader className="p-3 pb-2"><CardTitle className="text-sm">{ctx.t('bu.console.distribution')}</CardTitle></CardHeader>
        <CardContent className="p-3 pt-0">
          {([
            ['inRunning', stats.data?.instances_running ?? 0],
            ['inBlocked', stats.data?.instances_blocked ?? 0],
            ['ready', stats.data?.tasks_ready ?? 0],
            ['awaitingHuman', stats.data?.tasks_awaiting_human ?? 0],
            ['overdue', stats.data?.tasks_overdue ?? 0],
            ['done7d', stats.data?.tasks_completed_7d ?? 0],
          ] as const).map(([key, value]) => (
            <div key={key} className="flex items-center justify-between border-b border-dashed py-1.5 text-xs last:border-0">
              <span>{ctx.t(`bu.console.kpi.${key}`)}</span>
              <b className="tabular-nums">{value}</b>
            </div>
          ))}
          {/* Rework and the two waits: a missing sample prints an em dash, never
              0, because "no data" and "zero seconds" are different facts. */}
          {([
            ['rework7d', stats.data?.tasks_reworked_7d ?? 0],
            ['dispatchToAck', stats.data?.dispatch_to_ack_samples ? formatSeconds(stats.data.dispatch_to_ack_avg_seconds) : null],
            ['ackToDeliver', stats.data?.ack_to_deliver_samples ? formatSeconds(stats.data.ack_to_deliver_avg_seconds) : null],
          ] as const).map(([key, value]) => (
            <div key={key} data-bu-kpi={key} className="flex items-center justify-between border-b border-dashed py-1.5 text-xs last:border-0">
              <span>{ctx.t(`bu.console.kpi.${key}`)}</span>
              <b className="tabular-nums">{value ?? ctx.t('bu.task.none')}</b>
            </div>
          ))}
        </CardContent>
      </Card>
      <Card><CardContent className="p-3 text-xs text-muted-foreground">{ctx.t('bu.console.distributionNote')}</CardContent></Card>
    </div>
  )

  const rail = view === 'tasks' ? distribution : (
    <div className="flex flex-col gap-3 p-3">
      <Card>
        <CardHeader className="p-3 pb-2"><CardTitle className="text-sm">{ctx.t('bu.console.checks')}</CardTitle></CardHeader>
        <CardContent className="p-3 pt-0">
          {checks.length === 0 ? (
            <div className="text-xs text-muted-foreground">{ctx.t('bu.console.noChecks')}</div>
          ) : (
            <>
              <div className="grid grid-cols-3 gap-2 text-center">
                <div className="rounded-md bg-muted p-2"><div className="text-lg font-semibold text-success">{c.pass}</div><div className="text-xs text-muted-foreground">{ctx.t('bu.console.pass')}</div></div>
                <div className="rounded-md bg-muted p-2"><div className="text-lg font-semibold text-danger">{c.block}</div><div className="text-xs text-muted-foreground">{ctx.t('bu.console.block')}</div></div>
                <div className="rounded-md bg-muted p-2"><div className="text-lg font-semibold text-warning">{c.warn}</div><div className="text-xs text-muted-foreground">{ctx.t('bu.console.warn')}</div></div>
              </div>
              <div className="mt-3 flex flex-col gap-2">
                {checks.filter((x) => x.level !== 'pass').slice(0, 3).map((x) => (
                  <div key={x.id} className="border-b border-dashed pb-2 text-xs last:border-0">
                    <div className="font-medium">{x.id} {x.title}</div>
                    <div className="text-muted-foreground">{x.detail}</div>
                    {x.hint && <div className="mt-1 text-primary">{ctx.t('bu.console.hint')} → {x.hint}</div>}
                  </div>
                ))}
              </div>
            </>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader className="p-3 pb-2"><CardTitle className="text-sm">{ctx.t('bu.console.recentChanges')}</CardTitle></CardHeader>
        <CardContent className="p-3 pt-0">
          {!selected ? (
            <div className="text-xs text-muted-foreground">{ctx.t('bu.console.noRecent')}</div>
          ) : (versions.data ?? []).length === 0 ? (
            <div className="text-xs text-muted-foreground">{ctx.t('bu.console.noVersions')}</div>
          ) : (
            <div className="flex flex-col gap-1 text-xs">
              {(versions.data ?? []).slice(0, 5).map((v) => (
                <div key={v.id} className="flex items-center justify-between gap-2" data-rail-version={v.number}>
                  <span className="font-mono">{v.version}</span>
                  <span className="text-muted-foreground">{v.published_by ?? '—'} · {(v.created_at ?? '').slice(0, 10)}</span>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
      <Card><CardContent className="p-3 text-xs text-muted-foreground">{ctx.t('bu.console.railNote')}</CardContent></Card>
    </div>
  )

  const bindingDrawer = (
    <Drawer open={bindingOpen} onOpenChange={setBindingOpen}>
      <DrawerContent
        title={ctx.t('bu.console.bindings')}
        description={ctx.t('bu.console.bindingHint')}
        className="w-[min(480px,calc(100vw-2rem))]"
      >
        <div className="flex flex-col gap-4">
          {roleRows.length === 0 && <div className="text-sm text-muted-foreground">{ctx.t('bu.console.noRoles')}</div>}
          {(['human', 'agent'] as const).map((kind) => {
            const group = roleRows.filter((r) => (r.kind === 'agent' ? 'agent' : 'human') === kind)
            if (group.length === 0) return null
            return (
              <div key={kind}>
                <div className="mb-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  {kind === 'human' ? ctx.t('bu.console.human') : ctx.t('bu.console.agent')}
                </div>
                <div className="flex flex-col gap-2">
                  {group.map((r) => (
                    <div key={r.id} data-bind-role={r.id} data-bound={bindingDraft[r.id] ? 'true' : 'false'} className={`flex items-center gap-2 rounded-md border border-l-2 p-2 ${bindingDraft[r.id] ? 'border-l-transparent' : 'border-l-danger bg-danger/5'}`}>
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-sm font-medium">{r.name}</div>
                        <div className="text-xs text-muted-foreground">{r.kind}</div>
                      </div>
                      <Select value={bindingDraft[r.id] ?? ''} onValueChange={(v: string) => setBindingDraft((prev) => ({ ...prev, [r.id]: v }))}>
                        <SelectTrigger className="h-8 w-44 text-xs">
                          <SelectValue placeholder={ctx.t('bu.console.unboundOne')} />
                        </SelectTrigger>
                        <SelectContent>
                          {bindingOptions(r.kind ?? kind, agents, ctx.userId)
                            .filter((choice) => choice.value !== '')
                            .map((choice) => (
                              <SelectItem key={choice.value} value={choice.value}>
                                {choice.value.startsWith('u:') ? ctx.t('bu.console.me') : choice.label}
                              </SelectItem>
                            ))}
                        </SelectContent>
                      </Select>
                      <Button variant="ghost" size="sm" onClick={() => setBindingDraft((prev) => ({ ...prev, [r.id]: '' }))}>
                        {ctx.t('bu.console.clear')}
                      </Button>
                    </div>
                  ))}
                </div>
              </div>
            )
          })}
        </div>
        <DrawerFooter>
          <Button variant="outline" size="sm" onClick={() => setBindingOpen(false)}>{ctx.t('bu.console.cancel')}</Button>
          <Button size="sm" disabled={bindingBusy} onClick={() => void saveBindings()}>{ctx.t('bu.console.saveBindings')}</Button>
        </DrawerFooter>
      </DrawerContent>
    </Drawer>
  )

  const assetBindingDrawer = selected ? (
    <AssetBindingDrawer
      ctx={ctx}
      open={assetBindOpen}
      onClose={() => setAssetBindOpen(false)}
      unitId={selected.id}
      assets={bindableAssets}
      onSaved={() => lib.reload()}
    />
  ) : null

  const runDialog = selected && runOpen ? (
    <StartRunDialog
      ctx={ctx}
      buId={selected.id}
      buName={selected.name}
      initialWorkflow={runWorkflow === '1' ? undefined : runWorkflow}
      open
      onClose={() => go(`?bu=${encodeURIComponent(selected.id)}`)}
      onStarted={() => {
        ctx.toast.success(ctx.t('bu.console.started'))
        go(`?bu=${encodeURIComponent(selected.id)}&view=tasks`)
        runs.reload()
        taskList.reload()
      }}
    />
  ) : null

  const detail = view === 'tasks' && !selected ? tasksView : selected ? overview : library

  // A phone does not get the console at all: management lives on a desktop,
  // and the workbench's task panel is where execution happens.
  if (phone) {
    return null
  }

  return (
    <div data-bu-console className="flex h-full min-h-0 flex-col bg-background">
      {bindingDrawer}
      {assetBindingDrawer}
      {runDialog}
      <ImportDialog
        ctx={ctx}
        open={importMode !== null}
        mode={importMode ?? 'import'}
        onClose={() => setImportMode(null)}
        onImported={(id) => { lib.reload(); if (id) go(`?bu=${encodeURIComponent(id)}`) }}
      />
      <div
        className={`grid min-h-0 flex-1 grid-cols-1 ${
          railOpen
            ? 'md:grid-cols-[200px_minmax(0,1fr)_240px] lg:grid-cols-[280px_minmax(0,1fr)_320px]'
            : 'md:grid-cols-[200px_minmax(0,1fr)_36px] lg:grid-cols-[280px_minmax(0,1fr)_36px]'
        }`}
      >
        <aside className="min-h-0 border-r">{list}</aside>
        <section data-bu-detail="" className="min-h-0 overflow-y-auto">{detail}</section>
        {railOpen ? (
          <aside className="flex min-h-0 flex-col border-l">
            <div className="flex items-center justify-between border-b px-3 py-1.5">
              <span className="text-xs font-bold uppercase tracking-wide text-muted-foreground">
                {ctx.t('bu.console.col.checks')}
              </span>
              <button
                type="button"
                data-bu-rail-toggle="close"
                aria-label={ctx.t('bu.console.railCollapse')}
                className="rounded-md px-1.5 text-sm text-muted-foreground hover:bg-accent hover:text-foreground"
                onClick={() => setRailOpen(false)}
              >
                »
              </button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto">{rail}</div>
          </aside>
        ) : (
          <aside className="min-h-0 border-l">
            <button
              type="button"
              data-bu-rail-toggle="open"
              aria-label={ctx.t('bu.console.railExpand')}
              className="m-1 rounded-md px-1 text-sm text-muted-foreground hover:bg-accent hover:text-foreground"
              onClick={() => setRailOpen(true)}
            >
              «
            </button>
          </aside>
        )}
      </div>
    </div>
  )
}
