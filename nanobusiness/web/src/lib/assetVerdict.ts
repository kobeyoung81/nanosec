// The one place that turns an asset's content into a verdict.
//
// The service answers with an address — text, url, repo — and never judges it:
// which asset carries a verdict, and which field holds it, is a reading
// decision, so it lives in this table and nowhere else. Anything this module
// cannot read is "unknown": a wrong badge must never look like a pass.

/** The assets that carry a verdict, and the field inside their JSON body. */
export const VERDICT_ASSETS: Record<string, string> = { 'gate-report': 'exit_code' }

export type VerdictState = 'pass' | 'fail' | 'unknown'
export type Verdict = { state: VerdictState; code?: number }

/** What a row says about itself, badge or not: the four values the DOM carries. */
export type RowVerdictState = VerdictState | 'absent'

/** What the route answers: an address, a revision, and nothing judged. */
export type AssetAccess = { asset: string; revision?: number; media_type?: string; access?: unknown }

/** verdictField names the field this asset's verdict lives in, if it has one. */
export function verdictField(asset: string): string | null {
  return Object.prototype.hasOwnProperty.call(VERDICT_ASSETS, asset) ? VERDICT_ASSETS[asset] : null
}

/**
 * verdictFor judges one access. The rules are deliberately narrow: only inline
 * text is read, only a JSON object is considered, and only an integer code
 * decides anything. 0 passes, every other integer fails, everything else is
 * unknown (a url or a repo is content this module cannot see).
 */
export function verdictFor(access: unknown, field: string): Verdict {
  if (!access || typeof access !== 'object' || Array.isArray(access)) return { state: 'unknown' }
  const { kind, text } = access as { kind?: unknown; text?: unknown }
  if (kind !== 'text' || typeof text !== 'string' || text.trim() === '') return { state: 'unknown' }
  let body: unknown
  try {
    body = JSON.parse(text)
  } catch {
    return { state: 'unknown' }
  }
  if (!body || typeof body !== 'object' || Array.isArray(body)) return { state: 'unknown' }
  const code = (body as Record<string, unknown>)[field]
  if (typeof code !== 'number' || !Number.isInteger(code)) return { state: 'unknown' }
  return code === 0 ? { state: 'pass' } : { state: 'fail', code }
}

/**
 * verdictTargets lists the assets that need exactly one extra read. A row is a
 * target when its asset carries a verdict and a revision exists: revision 0 is
 * the binding's starting point, not something anyone produced.
 */
export function verdictTargets(rows: { asset: string; revision: number }[]): string[] {
  const out: string[] = []
  for (const row of rows) {
    if (verdictField(row.asset) === null || row.revision < 1 || out.includes(row.asset)) continue
    out.push(row.asset)
  }
  return out
}

/**
 * verdictRows is the revision each row currently shows: a read's latest produced
 * revision, a write's own. Either may be absent, which is revision 0.
 */
export function verdictRows(
  reads: { asset: string; latest?: number }[],
  writes: { asset: string; revision?: number }[],
): { asset: string; revision: number }[] {
  return [
    ...reads.map((r) => ({ asset: r.asset, revision: r.latest ?? 0 })),
    ...writes.map((w) => ({ asset: w.asset, revision: w.revision ?? 0 })),
  ]
}

/** verdictRowsKey changes exactly when a verdict has to be read again. */
export function verdictRowsKey(rows: { asset: string; revision: number }[]): string {
  return rows.map((row) => `${row.asset}@${row.revision}`).join(',')
}

/**
 * verdictState is the row's attribute: the verdict when there is one, "absent"
 * when the row carries none — an asset nobody judges, a task that produced no
 * revision, a 404, or a read that failed before it settled.
 */
export function verdictState(verdicts: Record<string, Verdict>, asset: string): RowVerdictState {
  return verdicts[asset]?.state ?? 'absent'
}

/** verdictText is the label, from the caller's translate function. */
export function verdictText(verdict: Verdict, t: (key: string, params?: Record<string, unknown>) => string): string {
  if (verdict.state === 'pass') return t('bu.task.assetVerdict.pass')
  if (verdict.state === 'fail') return t('bu.task.assetVerdict.fail', { code: verdict.code ?? 0 })
  return t('bu.task.assetVerdict.unknown')
}

/** verdictVariant maps a verdict onto the host's badge variants. */
export function verdictVariant(verdict: Verdict): 'success' | 'danger' | 'secondary' {
  if (verdict.state === 'pass') return 'success'
  if (verdict.state === 'fail') return 'danger'
  return 'secondary'
}
