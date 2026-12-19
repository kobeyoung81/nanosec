// The mapping is what a panel trusts; these cases pin the parts that are easy to
// get wrong: a state the service invented, a completed instance's age, a check
// that failed at warning level, and a multi-workflow container's keys.

import { describe, expect, it } from 'vitest'
import {
  ageText,
  checkTally,
  secondsSince,
  timeText,
  toBuRow,
  toCheckRows,
  toDefinition,
  toInboxRow,
  toRunRow,
  toTaskView,
  toTimelineRows,
} from './buData'

const NOW = new Date('2026-11-28T12:00:00Z')

describe('buData', () => {
  it('toBuRow keeps an unknown state out of the badge table', () => {
    const row = toBuRow({ id: 'x', name: '', state: 'weird', current_version: 3, updated_at: '2026-11-28T09:00:00Z' }, NOW)
    expect(row.state).toBe('draft')
    expect(row.name).toBe('x')
    expect(row.version).toBe('v3')
    // The list route carries no counts: -1 means "not measured yet".
    expect(row.pass).toBe(-1)
    expect(row.tasks).toBe(-1)
  })

  it('ageText spells minutes, hours and days', () => {
    const at = (minutes: number) => new Date(NOW.getTime() - minutes * 60_000).toISOString()
    expect(ageText(at(5), NOW)).toBe('5 分')
    expect(ageText(at(180), NOW)).toBe('3 小时')
    expect(ageText(at(60 * 24 * 3), NOW)).toBe('3 天')
    expect(ageText(undefined, NOW)).toBe('—')
  })

  it('toRunRow measures from blocked_since and sorts nothing', () => {
    const row = toRunRow(
      {
        id: 'wf1', bu_id: 'b', bu_name: 'B', workflow_id: 'prd', state: 'running',
        task_title: '技术评审', code: 'waiting_join', reason: '在等：设计评审通过',
        done: 3, total: 19, blocked_since: '2026-11-26T12:00:00Z', started_at: '2026-11-25T12:00:00Z',
      },
      NOW,
    )
    expect(row.blockedSince).toBe(2 * 86400)
    expect(row.age).toBe('2 天')
    expect(row.task).toBe('技术评审')
  })

  it('toRunRow shows when a completed instance ended', () => {
    const row = toRunRow(
      {
        id: 'wf2', bu_id: 'b', bu_name: 'B', workflow_id: 'prd', state: 'completed', code: 'done',
        done: 19, total: 19, started_at: '2026-11-26T12:00:00Z', ended_at: '2026-11-26T12:00:00Z',
      },
      NOW,
    )
    expect(row.age).toBe('11-26 20:00')
    expect(row.blockedSince).toBe(-1)
    expect(row.endedAt).toBe('2026-11-26T12:00:00Z')
    expect(row.done).toBe(19)
  })

  it('toRunRow shows when a cancelled instance was stopped', () => {
    const row = toRunRow(
      {
        id: 'wf3', bu_id: 'b', bu_name: 'B', workflow_id: 'prd', state: 'cancelled', code: 'done',
        done: 2, total: 5, started_at: '2026-11-20T00:30:00Z', ended_at: '2026-11-20T01:00:00Z',
      },
      NOW,
    )
    expect(row.age).toBe('11-20 09:00')
    expect(row.blockedSince).toBe(-1)
    expect(row.endedAt).toBe('2026-11-20T01:00:00Z')
  })

  it('toRunRow maps stalled and last_activity_at', () => {
    const row = toRunRow(
      {
        id: 'wf4', bu_id: 'b', bu_name: 'B', workflow_id: 'prd', state: 'running',
        task_title: 'T1', task_state: 'awaiting_human', task_stalled: true,
        code: 'stalled', reason: '已停摆', done: 1, total: 3,
        started_at: '2026-11-25T12:00:00Z', last_activity_at: '2026-11-28T11:30:00Z',
      },
      NOW,
    )
    expect(row.taskStalled).toBe(true)
    expect(row.lastActivityAt).toBe('2026-11-28T11:30:00Z')
  })

  it('toTaskView carries last_activity_at', () => {
    const view = toTaskView({
      task: {
        id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'awaiting_human',
        attempts: 1, updated_at: NOW.toISOString(), stalled: true,
        last_activity_at: '2026-11-28T11:30:00Z',
      },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
    })
    expect(view.stalled).toBe(true)
    expect(view.lastActivityAt).toBe('2026-11-28T11:30:00Z')
  })

  it('toInboxRow splits on actionability, not on the task state name', () => {
    const base = {
      task_id: 'wf1:R1', task_key: 'R1', title: '采集需求', bu_id: 'b', bu_name: 'B',
      workflow_id: 'wf1', state: 'ready', code: 'ready', action: '去处理', attempts: 0, updated_at: NOW.toISOString(),
    }
    const ready = toInboxRow(base, NOW)
    expect(ready.state).toBe('ready')
    expect(ready.action).toBe('领取')
    expect(ready.taskId).toBe('wf1:R1')
    const busy = toInboxRow({ ...base, state: 'in_progress', action: 'continue' }, NOW)
    expect(busy.state).toBe('blocked')
    expect(busy.action).toBe('继续')
  })

  it('toTaskView carries the dispatch count and the budget verdict', () => {
    const view = toTaskView({
      task: {
        id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'awaiting_human',
        attempts: 1, dispatch_attempts: 2, updated_at: NOW.toISOString(),
      },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
      task_spec: { id: 'R1', writes: [{ asset: 'architecture' }] },
      asset_views: [{
        asset: 'architecture', revision: 3, task: 'wf1:R1',
        budget: { unit: 'bytes', limit_bytes: 3072, actual_bytes: 4000, over: true, source: 'workflow' },
      }],
    })
    expect(view.dispatchAttempts).toBe(2)
    expect(view.ackWindowSeconds).toBe(300)
    expect(view.writes[0].budget).toEqual({
      unit: 'bytes', limit_bytes: 3072, actual_bytes: 4000, over: true, source: 'workflow',
    })
  })

  it('toTaskView carries the stalled mark for the resume button', () => {
    const view = toTaskView({
      task: {
        id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'in_progress',
        attempts: 1, dispatch_attempts: 2, updated_at: NOW.toISOString(), stalled: true,
      },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
    })
    expect(view.stalled).toBe(true)
    const live = toTaskView({
      task: { id: 'wf1:R2', workflow_id: 'wf1', task_key: 'R2', state: 'in_progress', attempts: 1, updated_at: NOW.toISOString() },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
    })
    expect(live.stalled).toBe(false)
  })

  it('toTaskView maps the receipt window and defaults it to five minutes', () => {
    const withWindow = toTaskView({
      task: { id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'assigned', attempts: 1, updated_at: NOW.toISOString() },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
      ack_window_seconds: 5,
    })
    expect(withWindow.ackWindowSeconds).toBe(5)
    const legacy = toTaskView({
      task: { id: 'wf1:R2', workflow_id: 'wf1', task_key: 'R2', state: 'assigned', attempts: 1, updated_at: NOW.toISOString() },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
    })
    expect(legacy.ackWindowSeconds).toBe(300)
  })

  it('toTaskView counts rounds from the round rows and keeps both asset lists', () => {
    const view = toTaskView({
      task: {
        id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'ready', attempts: 1, updated_at: NOW.toISOString(),
        rounds: [
          { round: 1, started_at: NOW.toISOString(), delivered_at: NOW.toISOString() },
          { round: 2, rework: true, started_at: NOW.toISOString(), caused_by: 'agent:reviewer',
            dispatched_at: NOW.toISOString(), acked_at: NOW.toISOString() },
        ],
      },
      workflow: { id: 'wf1', bu_id: 'product_line_a', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
      task_spec: {
        id: 'R1', title: '采集需求', grant: 'role:product_owner', preset: 'review', intent: '收到 ≥ 10 条反馈',
        reads: [{ asset: 'brief.md', revision: 2 }],
        writes: [{ asset: 'feedback.md' }],
      },
    })
    expect(view.round).toBe(2)
    expect(view.rework.count).toBe(1)
    expect(view.rework.lastBy).toBe('agent:reviewer')
    expect(view.durations.dispatchToAckSec).toBe(0)
    expect(view.durations.ackToDeliverSec).toBeUndefined()
    expect(view.writes[0].required).toBe(true)
    expect(view.reads[0].note).toContain('第 2 版')
    expect(view.writes[0].asset).toBe('feedback.md')
    expect(view.agentView).toContain('role:product_owner')
    expect(view.preset).toBe('review')
  })

  it('shows the brake author while the cap holds a task, not the previous bounce', () => {
    // A braked bounce appends no round, so the newest round is still a rework
    // round and the round's author would be the previous reviewer.
    const view = toTaskView({
      task: {
        id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'awaiting_human',
        attempts: 3, updated_at: NOW.toISOString(), awaiting_cause: 'rework_limit',
        awaiting_by: 'u:owner', awaiting_at: '2026-12-11T16:00:00Z',
        rounds: [
          { round: 1, started_at: NOW.toISOString() },
          { round: 2, rework: true, started_at: NOW.toISOString(), caused_by: 'agent:reviewer-1' },
          { round: 3, rework: true, started_at: NOW.toISOString(), caused_by: 'agent:reviewer-2' },
        ],
      },
      workflow: { id: 'wf1', bu_id: 'bu', workflow_id: 'prd', state: 'running', started_at: NOW.toISOString() },
      task_spec: { id: 'R1', rework_limit: 2 },
    })
    expect(view.rework.count).toBe(2)
    expect(view.rework.lastBy).toBe('u:owner')
    expect(view.rework.lastAt).toBe('2026-12-11T16:00:00Z')

    // Without a brake, the newest rework round still names its own author.
    const plain = toTaskView({
      task: {
        id: 'wf1:R1', workflow_id: 'wf1', task_key: 'R1', state: 'completed',
        attempts: 3, updated_at: NOW.toISOString(),
        rounds: [
          { round: 1, started_at: NOW.toISOString() },
          { round: 2, rework: true, started_at: NOW.toISOString(), caused_by: 'agent:reviewer-1' },
        ],
      },
      workflow: { id: 'wf1', bu_id: 'bu', workflow_id: 'prd', state: 'completed', started_at: NOW.toISOString() },
      task_spec: { id: 'R1', rework_limit: 2 },
    })
    expect(plain.rework.lastBy).toBe('agent:reviewer-1')
  })

  it('toTimelineRows names the engine and keeps the cause', () => {
    const rows = toTimelineRows(
      [
        { id: 'e1', seq: 1, type: 'workflow.started', cause: 'start', actor: 'u:x', at: NOW.toISOString() },
        { id: 'e2', seq: 2, type: 'task.ready', node: 'R1', cause: 'start', actor: 'engine', at: NOW.toISOString() },
      ],
      NOW,
    )
    expect(rows[0].actor).toBe('u:x')
    expect(rows[1].actor).toBe('引擎')
    expect(rows[1].text).toBe('task.ready R1')
    expect(rows[1].payload).toBe('cause: start')
  })

  it('toDefinition prefixes keys only when the container has several workflows', () => {
    const one = toDefinition({
      business_unit: {
        workflows: [
          { id: 'prd', tasks: [{ id: 'R1', title: '采集需求', grant: 'role:po', writes: [{ asset: 'brief.md' }] }], transitions: [{ activate: 'R2', on: { node: 'R1', outcome: 'done' } }] },
        ],
      },
    })
    expect(one.tasks[0].key).toBe('R1')
    expect(one.tasks[0].role).toBe('po')
    expect(one.tasks[0].output).toBe('brief.md')
    expect(one.transitions[0].from).toBe('R1')
    expect(one.transitions[0].to).toBe('R2')
    expect(one.transitions[0].condition).toBe('outcome = done')

    const many = toDefinition({
      business_unit: {
        workflows: [
          { id: 'a', tasks: [{ id: 'R1' }] },
          { id: 'b', tasks: [{ id: 'R1' }] },
        ],
      },
    })
    expect(many.tasks.map((t) => t.key)).toEqual(['a/R1', 'b/R1'])
  })

  it('toCheckRows keeps a failure at warning level warning', () => {
    const { rows } = toCheckRows([
      { id: 'S-1', level: 'block', ok: true },
      { id: 'C-5', level: 'warn', ok: false, hint: '运行时校验' },
      { id: 'W-3', level: 'block', ok: false, ids: ['P2'], hint: '改成 join:any' },
    ])
    expect(rows.map((r) => r.level)).toEqual(['pass', 'warn', 'block'])
    expect(rows[2].detail).toBe('P2')
    expect(rows[2].hint).toBe('改成 join:any')
    expect(rows[0].hint).toBeUndefined()
  })

  it('timeText reads today as a time and older as a date', () => {
    const same = new Date(NOW)
    same.setHours(9, 5, 0, 0)
    expect(timeText(same.toISOString(), NOW)).toBe('今天 09:05')
    expect(timeText('2026-11-02T03:04:00Z', NOW)).toMatch(/^11-0[23] \d\d:\d\d$/)
  })

  it('secondsSince never goes negative', () => {
    const future = new Date(NOW.getTime() + 60_000).toISOString()
    expect(secondsSince(future, NOW)).toBe(0)
  })
})

// The import wizard used to count by level, so twelve passing block-level checks
// read as twelve blockers and publishing was impossible. These pin the result
// reading instead.
const FOURTEEN: [string, string][] = [
  ['S-1', 'block'], ['B-1', 'block'], ['B-2', 'block'], ['W-1', 'block'],
  ['W-2', 'block'], ['W-3', 'block'], ['W-4', 'block'], ['W-5', 'warn'],
  ['W-6', 'block'], ['C-1', 'block'], ['C-2', 'block'], ['C-3', 'block'],
  ['C-4', 'block'], ['C-5', 'warn'],
]

describe('checkTally', () => {
  const all = FOURTEEN.map(([id, level]) => ({ id, level, ok: true }))

  it('passing block-level checks are not blockers', () => {
    const tally = checkTally(all)
    expect(tally.passed).toBe(14)
    expect(tally.blocked).toBe(0)
    expect(tally.warned).toBe(0)
    expect(tally.total).toBe(14)
    expect(tally.blockers).toEqual([])
  })

  it('a failing block check is the only blocker and keeps its ids', () => {
    const tally = checkTally(all.map((c) => c.id === 'B-2'
      ? { ...c, ok: false, ids: ['I1'], hint: 'grant 必须解析到角色；reads/writes 必须指向已声明资产' }
      : c))
    expect(tally.passed).toBe(13)
    expect(tally.blocked).toBe(1)
    expect(tally.blockers).toHaveLength(1)
    expect(tally.blockers[0].id).toBe('B-2')
    expect(tally.blockers[0].text).toContain('I1')
    expect(tally.blockers[0].text).toContain('grant')
  })

  it('a failing warn check warns without blocking', () => {
    const tally = checkTally(all.map((c) => c.id === 'W-5'
      ? { ...c, ok: false, ids: ['coverage.md'], hint: 'reads 没有上游 writes，或 writes 没人读' }
      : c))
    expect(tally.passed).toBe(13)
    expect(tally.blocked).toBe(0)
    expect(tally.warned).toBe(1)
    expect(tally.blockers).toEqual([])
  })

  it('an absent report tallies to zero', () => {
    expect(checkTally(undefined)).toEqual({ passed: 0, blocked: 0, warned: 0, total: 0, blockers: [] })
    expect(checkTally([]).total).toBe(0)
  })
})
