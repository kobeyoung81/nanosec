// The one place a business-unit state becomes a colour. Every surface reads
// this table, so "draft" cannot be green on one screen and grey on another.

export type BuState = 'draft' | 'active' | 'paused' | 'disabled' | 'closed' | 'archived'
export type Tone = 'neutral' | 'success' | 'warning' | 'danger' | 'info'

export const BU_STATES: BuState[] = ['draft', 'active', 'paused', 'disabled', 'closed', 'archived']

const TONES: Record<BuState, Tone> = {
  draft: 'neutral',
  active: 'success',
  paused: 'warning',
  disabled: 'neutral',
  closed: 'neutral',
  archived: 'neutral',
}

export function isBuState(value: string): value is BuState {
  return (BU_STATES as string[]).includes(value)
}

export function statusTone(state: string): Tone {
  return isBuState(state) ? TONES[state] : 'neutral'
}

/** The i18n key for a state; the label itself lives in the shell's locales. */
export function statusLabelKey(state: string): string {
  return `bu.status.${isBuState(state) ? state : 'unknown'}`
}

export type BlockCode =
  | 'waiting_join'
  | 'inputs_missing'
  | 'outputs_missing'
  | 'commitment_breached'
  | 'awaiting_ack'
  | 'awaiting_human'
  | 'rework_limit'
  | 'stalled'
  | 'turn_failed'

export const BLOCK_CODES: BlockCode[] = [
  'waiting_join',
  'inputs_missing',
  'outputs_missing',
  'commitment_breached',
  'awaiting_ack',
  'awaiting_human',
  'rework_limit',
  'stalled',
  'turn_failed',
]

/** Blocked reasons are sentences; the five templates live in the locales. */
export function blockCopyKey(code: string): string {
  return `bu.block.${(BLOCK_CODES as string[]).includes(code) ? code : 'waiting_join'}`
}

/** The short name a distribution line uses. The five sentence templates need
 *  parameters, so a count per reason would otherwise print the internal code. */
const CODE_LABELS: Record<string, string> = {
  waiting_join: '等汇合',
  inputs_missing: '缺资产',
  outputs_missing: '缺产出',
  commitment_breached: '超期',
  awaiting_ack: '待接手',
  awaiting_human: '待人工',
  rework_limit: '返工到顶',
  stalled: '已停摆',
  turn_failed: '回合失败',
}

export function blockLabel(code: string): string {
  return CODE_LABELS[code] ?? '其它'
}

/** taskStateLabel names the task's badge: a stalled task reads as stalled
 *  whatever state the engine currently keeps in the row. */
export function taskStateLabel(state: string, stalled: boolean | undefined): string {
  return stalled ? 'bu.taskState.stalled' : `bu.taskState.${state}`
}

/** canResumeTask is the resume button's rule: a stalled task in progress or
 *  waiting for a person, while the resume budget is not exhausted. */
export function canResumeTask(state: string, stalled: boolean | undefined, attempts: number): boolean {
  return Boolean(stalled) && (state === 'in_progress' || state === 'awaiting_human') && attempts - 1 < 5
}

/** The check summary column: pass count, plus the worst problem if any. */
export function checkSummary(pass: number, total: number, block: number, warn: number): string {
  if (block > 0) return `${pass}/${total} · ${block} 阻断`
  if (warn > 0) return `${pass}/${total} · ${warn} 警告`
  return `${pass}/${total} 通过`
}
