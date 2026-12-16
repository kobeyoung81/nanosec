// The one button an inbox row carries, decided by its block code.
//
// The design (图 4-2) puts exactly one action in the lower-right corner and makes
// the word follow the reason: a missing input sends the reader to the asset, a
// join sends them to the upstream task, an overdue commitment to escalation. The
// table lives here so a test can pin all seven cases and the panels stay dumb.

export type ActionKind = 'ack' | 'redispatch' | 'resume' | 'continue' | 'writes' | 'upstream' | 'escalate' | 'open'

export type RowAction = { label: string; kind: ActionKind }

const BY_CODE: Record<string, RowAction> = {
  waiting_join: { label: '查看上游', kind: 'upstream' },
  inputs_missing: { label: '去补资产', kind: 'writes' },
  outputs_missing: { label: '去提交', kind: 'writes' },
  commitment_breached: { label: '升级 / 转派', kind: 'escalate' },
  in_progress: { label: '继续', kind: 'continue' },
  awaiting_ack: { label: '确认接手', kind: 'ack' },
  awaiting_human: { label: '重新派发', kind: 'redispatch' },
  rework_limit: { label: '重新派发', kind: 'redispatch' },
  stalled: { label: '续派', kind: 'resume' },
  ready: { label: '去处理', kind: 'open' },
}

/** actionFor maps a row's state/code to the single button it shows. */
export function actionFor(code: string, state: 'ready' | 'blocked'): RowAction {
  const row = BY_CODE[code]
  if (row) return row
  return state === 'ready' ? BY_CODE.ready : { label: '打开', kind: 'open' }
}

/** implementation notes for the tests: keep the five design words exact. */
export const ACTION_LABELS = {
  waiting_join: '查看上游',
  inputs_missing: '去补资产',
  outputs_missing: '去提交',
  commitment_breached: '升级 / 转派',
} as const
