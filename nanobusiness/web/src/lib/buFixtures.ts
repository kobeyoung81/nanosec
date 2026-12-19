// Fixtures for the four faces. They are the exact numbers the visual spec
// asserts (4 BUs, 14 checks, 4 runs, 4 inbox rows, 19 tasks, 25 transitions), so
// the first render is reviewable before the API is wired.

import type { BuState } from './buStatus'

export type BuRow = {
  id: string
  name: string
  version: string
  /** Definition this unit was created from; absent on pre-split units. */
  specId?: string
  specNumber?: number
  state: BuState
  pass: number
  total: number
  block: number
  warn: number
  tasks: number
  transitions: number
  instances: number
  changedAt: string
  changedIso?: string
  changedBy: string
  deletedAt?: string
}

export const BU_ROWS: BuRow[] = [
  { id: 'software-team', name: '软件团队', version: 'v1.3.0', state: 'active', pass: 14, total: 14, block: 0, warn: 0, tasks: 19, transitions: 25, instances: 3, changedAt: '今天 09:12', changedBy: '陈可' },
  { id: 'creator-ops', name: '自媒体运营', version: 'v0.9.2', state: 'draft', pass: 12, total: 14, block: 0, warn: 2, tasks: 11, transitions: 14, instances: 0, changedAt: '昨天 18:40', changedBy: '陈可' },
  { id: 'cross-border', name: '跨境电商', version: 'v0.2.0', state: 'paused', pass: 13, total: 14, block: 1, warn: 0, tasks: 14, transitions: 18, instances: 2, changedAt: '周三 11:20', changedBy: '林一' },
  { id: 'compliance', name: '合规审计', version: 'v1.0.0', state: 'active', pass: 14, total: 14, block: 0, warn: 0, tasks: 8, transitions: 9, instances: 1, changedAt: '11-21', changedBy: '周律师' },
]

export type CheckRow = { id: string; title: string; group: string; level: 'pass' | 'block' | 'warn'; detail: string; hint?: string; path?: string }

export const CHECK_ROWS: CheckRow[] = [
  { id: 'S-1', title: 'schema 结构', group: '结构', level: 'pass', detail: '14 个字段、3 个 enum、封闭类型全部匹配' },
  { id: 'B-1', title: '流程 id 唯一', group: '容器', level: 'pass', detail: '19 条流程 id 无重复' },
  { id: 'B-2', title: '角色 / 资产解析', group: '容器', level: 'pass', detail: '7 个角色、9 份资产；scope 合法' },
  { id: 'W-1', title: '引用完整性', group: '流程', level: 'pass', detail: '所有 to 与 outcome 都指向存在的任务' },
  { id: 'W-2', title: '可达性', group: '流程', level: 'pass', detail: 'R1 → P4 全部可达，无孤岛' },
  { id: 'W-3', title: 'join 可满足', group: '流程', level: 'block', detail: 'P2 的 join=all 有一个 revise 入向，永远不会同时到齐', hint: '把 P2 的 join 改成 any，或让 R3 回到 R2 而不是 P1', path: 'workflows[0].tasks[4].join' },
  { id: 'W-4', title: 'outcome 覆盖', group: '流程', level: 'pass', detail: 'approve / revise / reject 三种结局都有去向' },
  { id: 'W-5', title: '读写一致', group: '流程', level: 'pass', detail: '每份 writes 都有下游 reads，反之亦然' },
  { id: 'W-6', title: '目标与闸门', group: '流程', level: 'pass', detail: '每个任务都有 intent 与完成条件' },
  { id: 'C-1', title: '调用目标存在', group: '调用', level: 'pass', detail: '无跨 BU 调用' },
  { id: 'C-2', title: '结果闭合', group: '调用', level: 'pass', detail: '调用返回都写进资产' },
  { id: 'C-3', title: '资产可见', group: '调用', level: 'pass', detail: '被调用方引用的资产都在本 BU 内' },
  { id: 'C-4', title: '递归', group: '调用', level: 'pass', detail: '无自调用' },
  { id: 'C-5', title: '动态来源', group: '调用', level: 'warn', detail: '3 处动态 token 标为「运行时校验」' },
]

export type RunRow = {
  id: string
  flow: string
  workflowName?: string
  task: string
  taskState?: string
  taskStalled?: boolean
  reason: string
  code: string
  state?: string
  age: string
  blockedSince: number
  lastActivityAt?: string
  endedAt?: string
  done?: number
  total?: number
  reasonParams?: Record<string, unknown>
}
export const RUN_ROWS: RunRow[] = [
  { id: '#1023', flow: '软件交付', task: 'P2 技术评审', reason: '在等：设计评审通过', code: 'waiting_join', state: 'running', age: '1 天', blockedSince: 86400 },
  { id: '#1022', flow: '软件交付', task: 'T3 测试', reason: '无法判定：缺少测试报告', code: 'intent_unknown', state: 'running', age: '2 天', blockedSince: 172800 },
  { id: '#1021', flow: '合规审计', task: 'A2 整改', reason: '已超期 6 小时，已通知合规官', code: 'commitment_breached', state: 'running', age: '6 小时', blockedSince: 21600 },
  { id: '#1024', flow: '软件交付', task: 'R3 需求修订', reason: '缺 brief.md（要求第 1 版以上）', code: 'inputs_missing', state: 'running', age: '4 小时', blockedSince: 14400 },
  { id: '#1020', flow: '软件交付', task: '—', reason: '完成 · intent = met', code: 'done', state: 'completed', age: '—', blockedSince: -1 },
]

// taskId / runId are only present on rows read from the service: the fixtures
// predate it, and the fixture task detail does not need them.
export type InboxRow = {
  key: string
  title: string
  bu: string
  run: string
  state: string
  reason: string
  due: string
  action: string
  taskId?: string
  runId?: string
  assignee?: string
  code?: string
  reasonParams?: Record<string, unknown>
}
export const INBOX_ROWS: InboxRow[] = [
  { key: 'R3', title: '需求修订', bu: '软件团队', run: '#1024', state: 'blocked', reason: '缺 brief.md（要求第 1 版以上）· 上游 R1 只提交了草稿', due: '今天 18:00', action: '去补资产' },
  { key: 'P2', title: '技术评审', bu: '软件团队', run: '#1023', state: 'blocked', reason: '在等：设计评审通过 · 上游 P1 还差 design.md', due: '明天', action: '去补资产' },
  { key: 'A2', title: '整改', bu: '合规审计', run: '#1021', state: 'blocked', reason: '已超期 6 小时，已通知合规官', due: '已超期', action: '去补资产' },
  { key: 'T2', title: '代码评审', bu: '软件团队', run: '#1019', state: 'ready', reason: '可以领取 · 租约 30 分钟，领取后其他人看不到', due: '今天 20:00', action: '领取' },
]

export const TASK_DETAIL = {
  key: 'R3',
  title: '需求修订',
  bu: '软件团队',
  run: '#1024',
  round: 2,
  rework: { count: 1, limit: 2, lastBy: 'agent:code-reviewer', lastAt: '2026-12-10T09:10:00Z' },
  durations: { dispatchToAckSec: 96, ackToDeliverSec: 5400 },
  dispatchAttempts: 1,
  ackWindowSeconds: 300,
  state: 'blocked',
  stalled: false,
  reads: [
    { asset: 'brief.md', state: 'missing', note: '缺失 · 需要 ≥ 第 1 版', latest: 1 },
    { asset: 'review.md', state: 'ok', note: '已满足 · 第 1 版已提交', latest: 1 },
  ],
  writes: [
    { asset: 'srs.md', state: 'missing', note: '还差 srs.md 未提交' },
    { asset: 'gate-report', state: 'filled', note: '第 2 版', revision: 2, produced: true },
  ],
  condition: 'srs.md 提交且 intent = met；评审意见逐条有回应。',
  reason: '还不能领取 · 缺 brief.md（要求第 1 版以上）。去催上游，或让上游重提一版。',
  agentView: 'Agent 视角：可读 brief.md / review.md，可写 srs.md / gate-report',
}

// The bodies the fixture detail reads against, so a visual check can tell a
// summary from a row that has none without a live service. An asset outside
// this table keeps the gate-report body readTaskAsset always answered with.
export const ASSET_BODIES: Record<string, { revision: number; media_type: string; access: unknown }> = {
  'brief.md': {
    revision: 2,
    media_type: 'text/markdown',
    access: {
      kind: 'text',
      text: '# 需求简报\n\n本轮只补两处说明。\n\n## 给下游的摘要\n\n'
        + '- 交付物只走任务级路由，不新增接口。\n'
        + '- 摘要解析放在前端纯函数，组件只做绑定。\n'
        + '- 非 inline 资产一律显示「未提供摘要」。\n',
    },
  },
  'review.md': {
    revision: 1,
    media_type: 'text/markdown',
    access: { kind: 'text', text: '# 评审意见\n\n评审通过；下一轮只按意见修订。\n' },
  },
  'gate-report': {
    revision: 2,
    media_type: 'application/json',
    access: { kind: 'text', text: '{"exit_code":0}' },
  },
}

export const TIMELINE = [
  { actor: '王锐', at: '09:12', text: 'R1 需求接收 完成', payload: 'brief.md 第 1 版' },
  { actor: '引擎', at: '09:12', text: 'task.ready R2', payload: 'cause: brief.md 提交' },
  { actor: '陈可', at: '11:40', text: 'R2 需求评审 完成', payload: 'outcome = revise' },
  { actor: '林一', at: '昨天 15:02', text: 'approval.added P2', payload: '票据 #apr-77' },
  { actor: '陈可', at: '今天 08:00', text: 'R3 需求修订 进行中 · 阻塞 4 小时', payload: '缺 brief.md 第 2 版' },
  { actor: '引擎', at: '今天 12:00', text: 'commitment.breached R3', payload: '已通知产品负责人' },
]

export const DEFINITION_TASKS = Array.from({ length: 19 }, (_, i) => {
  const keys = ['R1', 'R2', 'R3', 'P1', 'P2', 'T1', 'T2', 'T3', 'I1', 'I2', 'D1', 'D2', 'D3', 'S1', 'S2', 'P3', 'P4', 'M1', 'M2']
  const presets = ['需求接收', '需求评审', '需求修订', '方案设计', '技术评审', '开发实现', '代码评审', '测试', '集成', '集成评审', '部署', '部署评审', '部署验证', '安全检查', '安全复核', '发布准备', '发布审批', '维护', '复盘']
  return { key: keys[i], title: presets[i], role: i % 3 === 0 ? '产品负责人' : i % 3 === 1 ? '架构师 + 测试' : '开发', output: ['brief.md', 'review.md', 'srs.md', 'design.md'][i % 4], state: i < 3 ? '已完成' : '未激活', intent: i < 3 ? 'met' : '—' }
})

export const DEFINITION_TRANSITIONS = Array.from({ length: 25 }, (_, i) => ({
  id: `t${i + 1}`,
  from: DEFINITION_TASKS[i % 19].key,
  to: DEFINITION_TASKS[(i + 1) % 19].key,
  condition: i % 4 === 0 ? 'outcome = approved' : '提交即触发',
  gate: i % 5 === 0 ? '职责分离：评审人 ≠ 作者' : '',
}))
