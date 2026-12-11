import { useEffect, useState } from 'react'
import type { PanelContext } from '../../contract'
import { buApi } from '../../lib/buApi'
import type { AssetBinding } from '../../lib/buApi'
import type { Locator } from '../../lib/buData'

type Ui = Record<string, any>

/** One asset a unit may bind. `required` means the workflow reads it without
 *  ever writing it, so an instance cannot start until it has a read address. */
export type BindableAsset = {
  id: string
  name: string
  description?: string
  kind?: string
  required: boolean
}

type Draft = {
  readType: 'none' | 'uri' | 'repo' | 'artifact'
  uri: string
  media: string
  repoUrl: string
  repoRef: string
  repoPath: string
  space: string
  work: string
  seq: string
  writeType: 'none' | 'repo' | 'artifact'
  writeRepoUrl: string
  writeRepoRef: string
  writeSpace: string
  writeWork: string
}

const EMPTY: Draft = {
  readType: 'none', uri: '', media: '',
  repoUrl: '', repoRef: '', repoPath: '',
  space: '', work: '', seq: '',
  writeType: 'none', writeRepoUrl: '', writeRepoRef: '', writeSpace: '', writeWork: '',
}

function draftOf(b: AssetBinding | undefined): Draft {
  if (!b) return { ...EMPTY }
  const d = { ...EMPTY }
  const r = b.read
  if (r) {
    d.readType = r.type === 'repo' ? 'repo' : r.type === 'artifact' ? 'artifact' : r.type === 'uri' ? 'uri' : 'none'
    d.uri = r.uri ?? ''
    d.media = r.media_type ?? ''
    d.repoUrl = r.repo?.url ?? ''
    d.repoRef = r.repo?.ref ?? ''
    d.repoPath = r.repo?.path ?? ''
    d.space = r.artifact?.space ?? ''
    d.work = r.artifact?.id ?? ''
    d.seq = r.artifact?.seq ? String(r.artifact.seq) : ''
  }
  const w = b.write
  if (w) {
    d.writeType = w.type === 'repo' ? 'repo' : w.type === 'artifact' ? 'artifact' : 'none'
    d.writeRepoUrl = w.repo?.url ?? ''
    d.writeRepoRef = w.repo?.ref ?? ''
    d.writeSpace = w.artifact?.space ?? ''
    d.writeWork = w.artifact?.id ?? ''
  }
  return d
}

function readLocator(d: Draft): Locator | undefined {
  switch (d.readType) {
    case 'uri':
      return d.uri.trim() ? { type: 'uri', uri: d.uri.trim(), media_type: d.media.trim() || undefined } : undefined
    case 'repo':
      return d.repoUrl.trim() ? { type: 'repo', repo: { url: d.repoUrl.trim(), ref: d.repoRef.trim() || undefined, path: d.repoPath.trim() || undefined } } : undefined
    case 'artifact':
      return d.space.trim() ? { type: 'artifact', artifact: { space: d.space.trim(), id: d.work.trim() || undefined, seq: Number.parseInt(d.seq, 10) || undefined } } : undefined
    default:
      return undefined
  }
}

function writeLocator(d: Draft): Locator | undefined {
  if (d.writeType === 'repo') {
    return d.writeRepoUrl.trim() ? { type: 'repo', repo: { url: d.writeRepoUrl.trim(), ref: d.writeRepoRef.trim() || undefined } } : undefined
  }
  if (d.writeType === 'artifact') {
    return d.writeSpace.trim() ? { type: 'artifact', artifact: { space: d.writeSpace.trim(), id: d.writeWork.trim() || undefined } } : undefined
  }
  return undefined
}

/**
 * Asset bindings are the actual half of a definition's assets: where this unit
 * reads each one and, when it matters, where a new revision must be written.
 * They are defaults — a run may override them, and the run freezes what it got.
 */
export function AssetBindingDrawer({
  ctx, open, onClose, unitId, assets, onSaved,
}: {
  ctx: PanelContext
  open: boolean
  onClose: () => void
  unitId: string
  assets: BindableAsset[]
  onSaved?: () => void
}) {
  const ui = ctx.ui as Ui
  const { Button, Badge, Drawer, DrawerContent, DrawerFooter } = ui
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')

  useEffect(() => {
    if (!open || !unitId) return
    setNotice('')
    void buApi.assetBindings(unitId).then((rows) => {
      const byAsset: Record<string, AssetBinding> = {}
      for (const b of rows) byAsset[b.asset] = b
      const next: Record<string, Draft> = {}
      for (const a of assets) next[a.id] = draftOf(byAsset[a.id])
      setDrafts(next)
    }).catch((err) => setNotice(err instanceof Error ? err.message : String(err)))
  }, [open, unitId, assets.map((a) => a.id).join('|')])

  const patch = (id: string, next: Partial<Draft>) =>
    setDrafts((prev) => ({ ...prev, [id]: { ...(prev[id] ?? EMPTY), ...next } }))

  // Removing one binding is its own call, not "save with both sides empty": the
  // save path rejects an empty row, and an explicit button is what makes the
  // difference visible.
  const remove = async (asset: string) => {
    setBusy(true)
    setNotice('')
    try {
      const res = await buApi.deleteAssetBinding(unitId, asset)
      setDrafts((prev) => ({ ...prev, [asset]: { ...EMPTY } }))
      setNotice(ctx.t('bu.binding.removed', { asset }))
      onSaved?.()
      void res
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const save = async () => {
    const rows: AssetBinding[] = []
    const missing: string[] = []
    for (const a of assets) {
      const d = drafts[a.id] ?? EMPTY
      const read = readLocator(d)
      const write = writeLocator(d)
      if (a.required && !read) missing.push(a.id)
      if (!read && !write) continue
      rows.push({ asset: a.id, read, write })
    }
    if (missing.length > 0) {
      setNotice(`${ctx.t('bu.binding.missing')}：${missing.join('、')}`)
      return
    }
    setBusy(true)
    setNotice('')
    try {
      await buApi.setAssetBindings(unitId, rows)
      onSaved?.()
      onClose()
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Drawer open={open} onOpenChange={(next: boolean) => { if (!next) onClose() }}>
      <DrawerContent
        title={ctx.t('bu.binding.title')}
        description={ctx.t('bu.binding.hint')}
        className="w-[min(560px,calc(100vw-2rem))]"
      >
        <div className="flex flex-col gap-4" data-asset-bindings="">
          {assets.length === 0 && <div className="text-sm text-muted-foreground">{ctx.t('bu.binding.noAssets')}</div>}
          {assets.map((a) => {
            const d = drafts[a.id] ?? EMPTY
            return (
              <div key={a.id} data-binding-asset={a.id} data-binding-required={a.required ? 'true' : 'false'}
                className={`flex flex-col gap-2 rounded-md border border-l-2 p-3 ${a.required ? 'border-l-danger' : 'border-l-transparent'}`}>
                <div className="flex items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-sm font-medium">{a.name || a.id}</div>
                    <div className="truncate text-xs text-muted-foreground">{a.description || a.id}</div>
                  </div>
                  {a.required && <Badge variant="danger">{ctx.t('bu.binding.required')}</Badge>}
                  <button
                    type="button"
                    data-binding-remove={a.id}
                    disabled={busy}
                    onClick={() => void remove(a.id)}
                    className="rounded-md border px-2 py-1 text-xs text-muted-foreground hover:text-danger disabled:opacity-50"
                  >
                    {ctx.t('bu.binding.remove')}
                  </button>
                </div>

                <label className="flex items-center gap-2 text-xs">
                  <span className="w-16 shrink-0 text-muted-foreground">{ctx.t('bu.binding.read')}</span>
                  <select
                    data-binding-read-type={a.id}
                    value={d.readType}
                    onChange={(e) => patch(a.id, { readType: e.target.value as Draft['readType'] })}
                    className="h-8 rounded-md border bg-background px-2 text-xs"
                  >
                    <option value="none">{ctx.t('bu.binding.none')}</option>
                    <option value="uri">uri</option>
                    <option value="repo">repo</option>
                    <option value="artifact">artifact</option>
                  </select>
                  {d.readType === 'uri' && (
                    <>
                      <input data-binding-uri={a.id} value={d.uri} onChange={(e) => patch(a.id, { uri: e.target.value })}
                        placeholder="https://…" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                      <input data-binding-media={a.id} value={d.media} onChange={(e) => patch(a.id, { media: e.target.value })}
                        placeholder={ctx.t('bu.binding.media')} className="h-8 w-32 rounded-md border bg-background px-2 text-xs" />
                    </>
                  )}
                  {d.readType === 'repo' && (
                    <>
                      <input data-binding-repo-url={a.id} value={d.repoUrl} onChange={(e) => patch(a.id, { repoUrl: e.target.value })}
                        placeholder="git@gitee.com:org/app.git" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                      <input data-binding-repo-ref={a.id} value={d.repoRef} onChange={(e) => patch(a.id, { repoRef: e.target.value })}
                        placeholder="ref" className="h-8 w-24 rounded-md border bg-background px-2 text-xs" />
                    </>
                  )}
                  {d.readType === 'artifact' && (
                    <>
                      <input data-binding-space={a.id} value={d.space} onChange={(e) => patch(a.id, { space: e.target.value })}
                        placeholder="space" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                      <input data-binding-work={a.id} value={d.work} onChange={(e) => patch(a.id, { work: e.target.value })}
                        placeholder="work" className="h-8 w-32 rounded-md border bg-background px-2 text-xs" />
                      <input data-binding-seq={a.id} value={d.seq} onChange={(e) => patch(a.id, { seq: e.target.value })}
                        placeholder="seq" className="h-8 w-16 rounded-md border bg-background px-2 text-xs" />
                    </>
                  )}
                </label>

                <label className="flex items-center gap-2 text-xs">
                  <span className="w-16 shrink-0 text-muted-foreground">{ctx.t('bu.binding.write')}</span>
                  <select
                    data-binding-write-type={a.id}
                    value={d.writeType}
                    onChange={(e) => patch(a.id, { writeType: e.target.value as Draft['writeType'] })}
                    className="h-8 rounded-md border bg-background px-2 text-xs"
                  >
                    <option value="none">{ctx.t('bu.binding.agentDecides')}</option>
                    <option value="repo">repo</option>
                    <option value="artifact">artifact</option>
                  </select>
                  {d.writeType === 'repo' && (
                    <>
                      <input data-binding-write-repo={a.id} value={d.writeRepoUrl} onChange={(e) => patch(a.id, { writeRepoUrl: e.target.value })}
                        placeholder="git@gitee.com:org/app.git" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                      <input data-binding-write-ref={a.id} value={d.writeRepoRef} onChange={(e) => patch(a.id, { writeRepoRef: e.target.value })}
                        placeholder="refs/heads/…" className="h-8 w-36 rounded-md border bg-background px-2 text-xs" />
                    </>
                  )}
                  {d.writeType === 'artifact' && (
                    <>
                      <input data-binding-write-space={a.id} value={d.writeSpace} onChange={(e) => patch(a.id, { writeSpace: e.target.value })}
                        placeholder="space" className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-xs" />
                      <input data-binding-write-work={a.id} value={d.writeWork} onChange={(e) => patch(a.id, { writeWork: e.target.value })}
                        placeholder="work" className="h-8 w-32 rounded-md border bg-background px-2 text-xs" />
                    </>
                  )}
                </label>
              </div>
            )
          })}
          {notice && <div data-binding-notice="" className="rounded-md border border-danger/40 p-2 text-xs text-danger">{notice}</div>}
        </div>
        <DrawerFooter>
          <Button variant="outline" size="sm" onClick={onClose}>{ctx.t('bu.console.cancel')}</Button>
          <Button size="sm" disabled={busy} data-binding-save="" onClick={() => void save()}>{ctx.t('bu.console.saveBindings')}</Button>
        </DrawerFooter>
      </DrawerContent>
    </Drawer>
  )
}
