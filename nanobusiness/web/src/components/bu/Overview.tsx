// The overview is a status board, not a second definition page: two rows of
// numbers and the recent instances. The four content categories moved to their
// own tabs, so nothing here repeats them.
import type { PanelContext } from '../../contract'
import type { RunRow } from '../../lib/buFixtures'

type Ui = Record<string, any>

export type OverviewNumbers = {
  workflows: number
  parameters: number
  assets: number
  roles: number
  checks: { pass: number; total: number; block: number; warn: number }
  bindings: { bound: number; total: number }
  runs: number
}

export type OverviewKpis = {
  inRunning: number
  inBlocked: number
  ready: number
  awaitingHuman: number
  overdue: number
  done7d: number
}

function Chip({ id, label, value, note, tone, onClick, contentValue, bindings }: {
  id: string
  label: string
  value: number | string
  note?: string
  tone?: string
  onClick?: () => void
  contentValue?: string
  bindings?: boolean
}) {
  return (
    <button
      type="button"
      data-bu-chip={id}
      data-bu-kpi={id}
      data-content-bindings={bindings ? '' : undefined}
      onClick={onClick}
      className={`flex min-w-0 flex-1 items-baseline gap-2 rounded-md border px-2.5 py-1.5 text-left ${onClick ? 'hover:bg-accent/40' : 'cursor-default'}`}
    >
      <span data-content-value={contentValue} className={`text-lg font-semibold tabular-nums ${tone ?? ''}`}>{value}</span>
      <span className="truncate text-xs text-muted-foreground">{label}</span>
      {note && <span className="ml-auto shrink-0 text-[11px] text-muted-foreground">{note}</span>}
    </button>
  )
}

export function Overview({ ctx, numbers, kpis, runs, editing, unit, onOpenBindings, onOpenTasks, onEditUnit }: {
  ctx: PanelContext
  numbers: OverviewNumbers
  kpis: OverviewKpis
  runs: { rows: RunRow[]; total: number }
  editing: boolean
  unit: { name: string; version: string; description: string }
  onOpenBindings: () => void
  onOpenTasks: () => void
  onEditUnit: () => void
}) {
  const { Button, Badge, Card, CardHeader, CardTitle, CardContent, Table, TableHeader, TableBody, TableRow, TableHead, TableCell } = ctx.ui as Ui
  const rows = runs.rows.slice(0, 10)

  return (
    <div data-bu-overview="" className="flex flex-col gap-3">
      {editing && (
        <Card data-bu-unit-info="">
          <CardHeader className="flex flex-row items-center justify-between p-3 pb-2">
            <CardTitle className="text-sm">{ctx.t('bu.console.unitInfo')}</CardTitle>
            <Button size="sm" variant="outline" onClick={onEditUnit}>{ctx.t('bu.console.form.edit')}</Button>
          </CardHeader>
          <CardContent className="flex flex-wrap items-baseline gap-4 p-3 pt-0 text-sm">
            <span className="font-medium">{unit.name}</span>
            <Badge variant="secondary">v{unit.version}</Badge>
            <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{unit.description}</span>
          </CardContent>
        </Card>
      )}

      <div data-bu-chip-row="content" className="flex flex-wrap gap-2">
        <Chip id="workflows" contentValue="workflows" label={ctx.t('bu.console.content.workflows')} value={numbers.workflows} />
        <Chip id="parameters" contentValue="parameters" label={ctx.t('bu.console.content.parameters')} value={numbers.parameters} />
        <Chip id="assets" contentValue="assets" label={ctx.t('bu.console.content.assets')} value={numbers.assets} />
        <Chip id="roles" contentValue="roles" label={ctx.t('bu.console.content.roles')} value={numbers.roles} />
        <Chip
          id="checks"
          label={ctx.t('bu.console.checks')}
          value={`${numbers.checks.pass}/${numbers.checks.total}`}
          note={ctx.t('bu.console.checksLine', { block: numbers.checks.block, warn: numbers.checks.warn })}
          tone={numbers.checks.block > 0 ? 'text-danger' : numbers.checks.warn > 0 ? 'text-warning' : ''}
        />
        <Chip
          id="bindings"
          bindings
          label={ctx.t('bu.console.bindings')}
          value={`${numbers.bindings.bound}/${numbers.bindings.total}`}
          onClick={onOpenBindings}
        />
        <Chip id="runs" label={ctx.t('bu.console.runs')} value={numbers.runs} onClick={onOpenTasks} />
      </div>

      <div data-bu-chip-row="tasks" className="flex flex-wrap gap-2">
        <Chip id="inRunning" label={ctx.t('bu.console.kpi.inRunning')} value={kpis.inRunning} onClick={onOpenTasks} />
        <Chip id="inBlocked" label={ctx.t('bu.console.kpi.inBlocked')} value={kpis.inBlocked} tone="text-danger" onClick={onOpenTasks} />
        <Chip id="ready" label={ctx.t('bu.console.kpi.ready')} value={kpis.ready} onClick={onOpenTasks} />
        <Chip id="awaitingHuman" label={ctx.t('bu.console.kpi.awaitingHuman')} value={kpis.awaitingHuman} tone={kpis.awaitingHuman > 0 ? 'text-danger' : ''} onClick={onOpenTasks} />
        <Chip id="overdue" label={ctx.t('bu.console.kpi.overdue')} value={kpis.overdue} tone="text-danger" onClick={onOpenTasks} />
        <Chip id="done7d" label={ctx.t('bu.console.kpi.done7d')} value={kpis.done7d} onClick={onOpenTasks} />
      </div>

      <Card className="w-full overflow-hidden" data-bu-recent-runs="">
        <CardHeader className="flex flex-row items-center justify-between p-3 pb-2">
          <CardTitle className="text-sm">{ctx.t('bu.console.recentRuns')}</CardTitle>
          <Button variant="ghost" size="sm" data-open-tasks="" onClick={onOpenTasks}>{ctx.t('bu.console.recentAll')}</Button>
        </CardHeader>
        <CardContent className="p-0">
          {rows.length === 0 ? (
            <div className="p-3 text-xs text-muted-foreground">{ctx.t('bu.console.noRuns')}</div>
          ) : (
            <Table>
              <TableHeader><TableRow>
                <TableHead>#</TableHead>
                <TableHead>{ctx.t('bu.console.col.workflow')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.task')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.state')}</TableHead>
                <TableHead>{ctx.t('bu.console.col.updated')}</TableHead>
              </TableRow></TableHeader>
              <TableBody>
                {rows.map((r) => (
                  <TableRow key={r.id} data-recent-run={r.id}>
                    <TableCell className="font-mono text-xs">{r.id.slice(-6)}</TableCell>
                    <TableCell className="text-xs">{r.flow}</TableCell>
                    <TableCell className="text-xs">{r.task}</TableCell>
                    <TableCell className="text-xs">{r.code}{r.reason ? ` · ${r.reason}` : ''}</TableCell>
                    <TableCell className="text-xs text-muted-foreground">{r.age}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
