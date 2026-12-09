import { useEffect, useState } from 'react'
import { buApi } from '../../lib/buApi'
import type { SpecRow } from '../../lib/buApi'
import type { PanelContext } from '../../contract'

type Ui = Record<string, any>

/**
 * The definition library: one row per imported BusinessUnitSpec.
 *
 * A definition is a document, not a deployment. Units are created from a
 * version and keep their own copy, bindings and runs; this face is where you
 * see how many units follow a definition and open another one from it.
 */
export function SpecLibrary({
  ctx, onOpenUnit,
}: {
  ctx: PanelContext
  onOpenUnit: (id: string) => void
}) {
  const ui = ctx.ui as Ui
  const {
    Button, Badge, Card, Input, Skeleton, EmptyState,
    Table, TableHeader, TableBody, TableRow, TableHead, TableCell,
  } = ui
  const [rows, setRows] = useState<SpecRow[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState('')
  const [unitId, setUnitId] = useState<Record<string, string>>({})
  const [unitName, setUnitName] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState('')

  const reload = () => {
    setLoading(true)
    setError('')
    buApi.specs()
      .then(setRows)
      .catch((err) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setLoading(false))
  }
  useEffect(reload, [])

  const create = async (row: SpecRow) => {
    const id = (unitId[row.id] ?? '').trim()
    const name = (unitName[row.id] ?? row.name ?? '').trim()
    setBusy(row.id)
    setError('')
    try {
      const res = await buApi.createUnit({
        spec_id: row.id,
        spec_version: row.latest,
        unit_id: id || undefined,
        name: name || undefined,
      })
      const created = res?.business_unit?.id
      setCreating('')
      reload()
      if (created) onOpenUnit(created)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy('')
    }
  }

  if (loading) {
    return (
      <div data-bu-face="specs" className="flex flex-col gap-2 p-4">
        <Skeleton className="h-8 w-40" />
        <Skeleton className="h-24 w-full" />
      </div>
    )
  }

  return (
    <div data-bu-face="specs" className="flex flex-col gap-3 p-4">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">
          {ctx.t('bu.spec.title')} <span className="text-sm font-medium text-muted-foreground">{rows.length}</span>
        </h1>
        <p className="mt-1 text-sm text-muted-foreground">{ctx.t('bu.spec.subtitle')}</p>
      </div>
      {error && (
        <div data-spec-error="" className="rounded-md border border-danger/40 p-3 text-sm text-danger">{error}</div>
      )}
      {rows.length === 0 ? (
        <EmptyState title={ctx.t('bu.spec.title')} description={ctx.t('bu.spec.empty')} />
      ) : (
        <Card className="overflow-hidden">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{ctx.t('bu.spec.col.name')}</TableHead>
                <TableHead>{ctx.t('bu.spec.col.version')}</TableHead>
                <TableHead>{ctx.t('bu.spec.col.versions')}</TableHead>
                <TableHead>{ctx.t('bu.spec.col.units')}</TableHead>
                <TableHead>{ctx.t('bu.spec.col.updated')}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.id} data-spec-row="" data-spec-id={row.id}>
                  <TableCell>
                    <div className="font-medium" data-spec-name={row.id}>{row.name || row.id}</div>
                    <div className="font-mono text-xs text-muted-foreground">{row.id}</div>
                  </TableCell>
                  <TableCell className="font-mono text-xs">
                    {row.version ? `v${row.version}` : `#${row.latest}`}
                  </TableCell>
                  <TableCell className="font-mono text-xs">{row.versions}</TableCell>
                  <TableCell>
                    <div className="flex flex-wrap items-center gap-1">
                      <Badge variant="secondary">{row.unit_count}</Badge>
                      {(row.units ?? []).map((u) => (
                        <button
                          key={u.id}
                          type="button"
                          data-spec-unit={u.id}
                          onClick={() => onOpenUnit(u.id)}
                          className="rounded border px-1.5 py-0.5 text-xs hover:bg-muted"
                        >
                          {u.name || u.id}
                        </button>
                      ))}
                    </div>
                  </TableCell>
                  <TableCell className="text-xs text-muted-foreground">
                    {(row.updated_at ?? '').slice(0, 10)}
                  </TableCell>
                  <TableCell>
                    {creating === row.id ? (
                      <div className="flex flex-col items-end gap-1">
                        <Input
                          data-spec-name={row.id}
                          value={unitName[row.id] ?? row.name ?? ''}
                          placeholder={ctx.t('bu.spec.unitName')}
                          onChange={(e: { target: { value: string } }) =>
                            setUnitName((prev) => ({ ...prev, [row.id]: e.target.value }))}
                          className="h-7 w-48 text-xs"
                        />
                        <div className="flex items-center gap-1">
                          <Input
                            data-spec-unit-id={row.id}
                            value={unitId[row.id] ?? ''}
                            placeholder={ctx.t('bu.spec.unitIdHint')}
                            onChange={(e: { target: { value: string } }) =>
                              setUnitId((prev) => ({ ...prev, [row.id]: e.target.value }))}
                            className="h-7 w-36 text-xs"
                          />
                          <Button
                            data-spec-create={row.id}
                            size="sm"
                            disabled={busy === row.id}
                            onClick={() => void create(row)}
                          >
                            {ctx.t('bu.spec.create')}
                          </Button>
                          <Button size="sm" variant="ghost" onClick={() => setCreating('')}>
                            {ctx.t('bu.console.cancel')}
                          </Button>
                        </div>
                      </div>
                    ) : (
                      <Button data-spec-new={row.id} size="sm" variant="outline" onClick={() => setCreating(row.id)}>
                        {ctx.t('bu.spec.newUnit')}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
      <p className="text-xs text-muted-foreground">{ctx.t('bu.spec.createHint')}</p>
    </div>
  )
}
