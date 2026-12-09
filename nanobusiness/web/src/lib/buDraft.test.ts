import { describe, expect, it } from 'vitest'
import {
  addAsset,
  addParameter,
  addRole,
  addTask,
  addTransition,
  addWorkflow,
  listAssets,
  listParameters,
  listRoles,
  listTasks,
  listWorkflows,
  parseSpec,
  removeAsset,
  removeParameter,
  removeRole,
  removeTask,
  removeTransition,
  removeWorkflow,
  sameSpec,
  stringifySpec,
  uniqueID,
  updateAsset,
  updateParameter,
  updateRole,
  updateTask,
  updateTransition,
  updateUnit,
  updateWorkflow,
  type SpecDoc,
} from './buDraft'

const doc = (): SpecDoc => ({
  business_unit: {
    id: 'bu',
    name: '单元',
    version: '1.0.0',
    description: '',
    parameters: [{ id: 'client', type: 'string', required: true }],
    roles: [{ id: 'po', name: '负责人', kind: 'human' }],
    assets: [{ id: 'brief.md', name: '简报', scope: 'unit' }],
    workflows: [{
      id: 'delivery',
      name: '交付',
      description: '',
      intent: 'srs.md 存在',
      parameters: [{ id: 'sla', type: 'number', default: 48 }],
      assets: [{ id: 'srs.md', name: '需求', scope: 'workflow' }],
      tasks: [{
        id: 'R1',
        title: '采集',
        grant: 'role:po',
        guard: 'asset_version_gt(brief.md,0)',
        reads: [{ asset: 'brief.md' }],
        writes: [{ asset: 'srs.md' }],
        assets: [{ id: 'note.md', name: '备注', scope: 'task' }],
      }],
      transitions: [{ id: 't1', on: { type: 'task.completed', node: 'R1', outcome: 'done' }, activate: '$end' }],
    }],
  },
})

describe('buDraft', () => {
  it('parseSpec accepts a document and reports a broken one', () => {
    expect(parseSpec(stringifySpec(doc())).doc?.business_unit.id).toBe('bu')
    expect(parseSpec('{').error).not.toBe('')
    expect(parseSpec('{"business_unit":null}').error).toBe('business_unit is missing')
    expect(parseSpec('[]').error).toBe('not an object')
  })

  it('lists parameters with their location', () => {
    const rows = listParameters(doc().business_unit)
    expect(rows.map((r) => r.key)).toEqual(['unit:client', 'wf:delivery/sla'])
    expect(rows[1]).toMatchObject({ scope: 'workflow', wfIndex: 0, scopeName: '交付', index: 0 })
  })

  it('lists assets at all three scopes', () => {
    const rows = listAssets(doc().business_unit)
    expect(rows.map((r) => `${r.scope}:${r.value.id}`)).toEqual(['unit:brief.md', 'workflow:srs.md', 'task:note.md'])
    expect(rows[2]).toMatchObject({ wfIndex: 0, taskIndex: 0, index: 0 })
  })

  it('lists roles, workflows, tasks and transitions with keys', () => {
    const bu = doc().business_unit
    expect(listRoles(bu)[0].key).toBe('po')
    expect(listWorkflows(bu)[0]).toMatchObject({ key: 'delivery', tasks: 1, transitions: 1, assets: 1 })
    expect(listTasks(bu, 0)[0].key).toBe('delivery/R1')
  })

  it('adds and updates a parameter without touching the source document', () => {
    const base = doc()
    const next = addParameter(base, { scope: 'unit' }, { id: 'region', type: 'string' })
    expect(base.business_unit.parameters).toHaveLength(1)
    expect(next.business_unit.parameters).toHaveLength(2)
    const renamed = updateParameter(next, { scope: 'unit' }, { id: 'region', description: '区域' }, 1)
    expect(renamed.business_unit.parameters?.[1].description).toBe('区域')
  })

  it('updates a workflow-scoped parameter in place', () => {
    const next = updateParameter(doc(), { scope: 'workflow', wfIndex: 0 }, { id: 'sla', default: 24 }, 0)
    expect(next.business_unit.workflows?.[0].parameters?.[0].default).toBe(24)
    expect(next.business_unit.parameters?.[0].id).toBe('client')
  })

  it('removes the parameter at the requested index', () => {
    const next = removeParameter(doc(), { scope: 'workflow', wfIndex: 0 }, 0)
    expect(next.business_unit.workflows?.[0].parameters).toEqual([])
  })

  it('adds, updates and removes a task-scoped asset', () => {
    const added = addAsset(doc(), { scope: 'task', wfIndex: 0, taskIndex: 0 }, { id: 'log.md', scope: 'task' })
    expect(added.business_unit.workflows?.[0].tasks?.[0].assets).toHaveLength(2)
    const updated = updateAsset(added, { scope: 'task', wfIndex: 0, taskIndex: 0 }, { id: 'log.md', description: '日志' }, 1)
    expect(updated.business_unit.workflows?.[0].tasks?.[0].assets?.[1].description).toBe('日志')
    const removed = removeAsset(updated, { scope: 'task', wfIndex: 0, taskIndex: 0 }, 1)
    expect(removed.business_unit.workflows?.[0].tasks?.[0].assets).toHaveLength(1)
  })

  it('removes a unit asset by index', () => {
    const next = removeAsset(doc(), { scope: 'unit' }, 0)
    expect(next.business_unit.assets).toEqual([])
  })

  it('adds, updates and removes a role', () => {
    const added = addRole(doc(), { id: 'qa', kind: 'agent' })
    expect(added.business_unit.roles).toHaveLength(2)
    const updated = updateRole(added, 1, { id: 'qa', name: '测试' })
    expect(updated.business_unit.roles?.[1].name).toBe('测试')
    expect(removeRole(updated, 1).business_unit.roles).toHaveLength(1)
  })

  it('adds, updates and removes a workflow', () => {
    const added = addWorkflow(doc(), { id: 'release', name: '发布', tasks: [], transitions: [] })
    expect(added.business_unit.workflows).toHaveLength(2)
    const updated = updateWorkflow(added, 1, { id: 'release', name: '上线' })
    expect(updated.business_unit.workflows?.[1].name).toBe('上线')
    expect(removeWorkflow(updated, 1).business_unit.workflows).toHaveLength(1)
  })

  it('updates a task and keeps fields it does not know', () => {
    const next = updateTask(doc(), { wfIndex: 0, taskIndex: 0 }, { id: 'R1', title: '收集需求' })
    const task = next.business_unit.workflows?.[0].tasks?.[0]
    expect(task?.title).toBe('收集需求')
    // guard is data the runtime ignores today; the editor must not eat it.
    expect(task?.guard).toBe('asset_version_gt(brief.md,0)')
    expect(task?.reads).toEqual([{ asset: 'brief.md' }])
  })

  it('adds and removes a task', () => {
    const added = addTask(doc(), 0, { id: 'R2', grant: 'role:po' })
    expect(added.business_unit.workflows?.[0].tasks).toHaveLength(2)
    const removed = removeTask(added, { wfIndex: 0, taskIndex: 1 })
    expect(removed.business_unit.workflows?.[0].tasks).toHaveLength(1)
    // Deleting a task does not rewrite transitions; the checks report the dangling edge.
    expect(removed.business_unit.workflows?.[0].transitions).toHaveLength(1)
  })

  it('adds, updates and removes a transition', () => {
    const added = addTransition(doc(), 0, { id: 't2', on: { type: 'task.completed' }, activate: 'R1' })
    expect(added.business_unit.workflows?.[0].transitions).toHaveLength(2)
    const updated = updateTransition(added, { wfIndex: 0, transitionIndex: 1 }, { id: 't2', activate: '$end' })
    expect(updated.business_unit.workflows?.[0].transitions?.[1].activate).toBe('$end')
    expect(removeTransition(updated, { wfIndex: 0, transitionIndex: 1 }).business_unit.workflows?.[0].transitions).toHaveLength(1)
  })

  it('updateUnit changes the editable fields and refuses the id', () => {
    const next = updateUnit(doc(), { id: 'other', name: '新名字' })
    expect(next.business_unit.id).toBe('bu')
    expect(next.business_unit.name).toBe('新名字')
  })

  it('uniqueID skips ids already in use', () => {
    expect(uniqueID('p', [])).toBe('p1')
    expect(uniqueID('p', ['p1', 'p3'])).toBe('p2')
    expect(uniqueID('t', ['t1', 't2'])).toBe('t3')
  })

  it('sameSpec ignores key order but sees a value change', () => {
    expect(sameSpec({ a: 1, b: { c: 2, d: 3 } }, { b: { d: 3, c: 2 }, a: 1 })).toBe(true)
    expect(sameSpec({ a: 1 }, { a: 2 })).toBe(false)
    expect(sameSpec([1, 2], [2, 1])).toBe(false)
  })
})
