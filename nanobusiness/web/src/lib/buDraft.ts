// The draft editor's pure half: read the spec document, list the pieces with
// their location, and apply one edit at a time.
//
// Every mutator returns a NEW document and never touches the one it was given:
// the page keeps the previous document as the "unsaved" baseline, and React
// re-renders from the new one. Fields the editor does not know (guard, or any
// future key) ride along untouched — the forms patch, they never rebuild.

export type Json = Record<string, any>

export type ParameterSpec = {
  id: string
  type?: string
  required?: boolean
  default?: unknown
  description?: string
  enum?: unknown[]
  [key: string]: unknown
}

export type RoleSpec = {
  id: string
  name?: string
  kind?: string
  description?: string
  /** How this role does the job; the old key is read as a fallback. */
  manual?: string
  default_prompt?: string
  models?: string[]
  skills?: string[]
  tools?: string[]
  mcp?: string[]
  [key: string]: unknown
}

export type AssetRef = { asset: string; revision?: number; required?: boolean; [key: string]: unknown }

export type AssetSpec = {
  id: string
  name?: string
  description?: string
  schema_hint?: string
  scope?: string
  kind?: string
  [key: string]: unknown
}

export type TaskSpec = {
  id: string
  title?: string
  description?: string
  prompt?: string
  preset?: string
  grant?: string
  intent?: string | Json
  commitment?: Json
  reads?: AssetRef[]
  writes?: AssetRef[]
  assets?: AssetSpec[]
  join?: { strategy: string; k?: number }
  call?: Json
  guard?: string
  /** How many times a transition may send this task back; absent = no cap. */
  rework_limit?: number
  [key: string]: unknown
}

export type TransitionSpec = {
  id: string
  on: { type?: string; node?: string; outcome?: string }
  when?: string[]
  activate: string
  priority?: number
  [key: string]: unknown
}

export type WorkflowSpec = {
  id: string
  name?: string
  description?: string
  intent?: string | Json
  parameters?: ParameterSpec[]
  assets?: AssetSpec[]
  tasks?: TaskSpec[]
  transitions?: TransitionSpec[]
  [key: string]: unknown
}

export type BusinessUnitSpec = {
  id: string
  name?: string
  version?: string
  description?: string
  parameters?: ParameterSpec[]
  roles?: RoleSpec[]
  assets?: AssetSpec[]
  workflows?: WorkflowSpec[]
  [key: string]: unknown
}

export type SpecDoc = { business_unit: BusinessUnitSpec }

export type ParamLoc = { scope: 'unit' } | { scope: 'workflow'; wfIndex: number }
export type AssetLoc =
  | { scope: 'unit' }
  | { scope: 'workflow'; wfIndex: number }
  | { scope: 'task'; wfIndex: number; taskIndex: number }
export type TaskLoc = { wfIndex: number; taskIndex: number }
export type TransitionLoc = { wfIndex: number; transitionIndex: number }

export type LocatedParameter = { key: string; scope: 'unit' | 'workflow'; wfIndex?: number; scopeName: string; index: number; value: ParameterSpec }
export type LocatedAsset = { key: string; scope: 'unit' | 'workflow' | 'task'; wfIndex?: number; taskIndex?: number; scopeName: string; index: number; value: AssetSpec }
export type LocatedRole = { key: string; index: number; value: RoleSpec }
export type LocatedWorkflow = { key: string; index: number; value: WorkflowSpec; tasks: number; transitions: number; assets: number }
export type LocatedTask = { key: string; index: number; value: TaskSpec }
export type LocatedTransition = { key: string; index: number; value: TransitionSpec }

// --- reading -------------------------------------------------------------

export function parseSpec(text: string): { doc: SpecDoc | null; error: string } {
  try {
    const parsed = JSON.parse(text) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { doc: null, error: 'not an object' }
    }
    const doc = parsed as SpecDoc
    if (!doc.business_unit || typeof doc.business_unit !== 'object') {
      return { doc: null, error: 'business_unit is missing' }
    }
    return { doc, error: '' }
  } catch (err) {
    return { doc: null, error: err instanceof Error ? err.message : String(err) }
  }
}

export function stringifySpec(doc: SpecDoc): string {
  return JSON.stringify(doc, null, 2)
}

export function businessUnit(doc: SpecDoc | null): BusinessUnitSpec | null {
  return doc?.business_unit ?? null
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

// --- listing -------------------------------------------------------------

export function listParameters(bu: BusinessUnitSpec | null): LocatedParameter[] {
  if (!bu) return []
  const out: LocatedParameter[] = []
  for (const [index, value] of (bu.parameters ?? []).entries()) {
    out.push({ key: `unit:${value.id}`, scope: 'unit', scopeName: '', index, value })
  }
  for (const [wfIndex, wf] of (bu.workflows ?? []).entries()) {
    for (const [index, value] of (wf.parameters ?? []).entries()) {
      out.push({ key: `wf:${wf.id}/${value.id}`, scope: 'workflow', wfIndex, scopeName: wf.name || wf.id, index, value })
    }
  }
  return out
}

export function listAssets(bu: BusinessUnitSpec | null): LocatedAsset[] {
  if (!bu) return []
  const out: LocatedAsset[] = []
  for (const [index, value] of (bu.assets ?? []).entries()) {
    out.push({ key: `unit:${value.id}`, scope: 'unit', scopeName: '', index, value })
  }
  for (const [wfIndex, wf] of (bu.workflows ?? []).entries()) {
    for (const [index, value] of (wf.assets ?? []).entries()) {
      out.push({ key: `wf:${wf.id}/${value.id}`, scope: 'workflow', wfIndex, scopeName: wf.name || wf.id, index, value })
    }
    for (const [taskIndex, task] of (wf.tasks ?? []).entries()) {
      for (const [index, value] of (task.assets ?? []).entries()) {
        out.push({
          key: `task:${wf.id}/${task.id}/${value.id}`,
          scope: 'task', wfIndex, taskIndex, scopeName: `${wf.name || wf.id} / ${task.title || task.id}`,
          index, value,
        })
      }
    }
  }
  return out
}

export function listRoles(bu: BusinessUnitSpec | null): LocatedRole[] {
  return (bu?.roles ?? []).map((value, index) => ({ key: value.id, index, value }))
}

export function listWorkflows(bu: BusinessUnitSpec | null): LocatedWorkflow[] {
  return (bu?.workflows ?? []).map((value, index) => ({
    key: value.id,
    index,
    value,
    tasks: (value.tasks ?? []).length,
    transitions: (value.transitions ?? []).length,
    assets: (value.assets ?? []).length,
  }))
}

export function listTasks(bu: BusinessUnitSpec | null, wfIndex: number): LocatedTask[] {
  const wf = bu?.workflows?.[wfIndex]
  return (wf?.tasks ?? []).map((value, index) => ({ key: `${wf?.id ?? wfIndex}/${value.id}`, index, value }))
}

export function listTransitions(bu: BusinessUnitSpec | null, wfIndex: number): LocatedTransition[] {
  const wf = bu?.workflows?.[wfIndex]
  return (wf?.transitions ?? []).map((value, index) => ({ key: `${wf?.id ?? wfIndex}/${value.id}`, index, value }))
}

// --- editing -------------------------------------------------------------

function mutate(doc: SpecDoc, fn: (bu: BusinessUnitSpec) => void): SpecDoc {
  const next = clone(doc)
  fn(next.business_unit)
  return next
}

export function updateUnit(doc: SpecDoc, patch: Partial<BusinessUnitSpec>): SpecDoc {
  const { id: _ignored, ...rest } = patch
  return mutate(doc, (bu) => { Object.assign(bu, rest) })
}

export function addParameter(doc: SpecDoc, loc: ParamLoc, value: ParameterSpec): SpecDoc {
  return mutate(doc, (bu) => {
    if (loc.scope === 'unit') {
      bu.parameters = [...(bu.parameters ?? []), value]
      return
    }
    const wf = bu.workflows?.[loc.wfIndex]
    if (wf) wf.parameters = [...(wf.parameters ?? []), value]
  })
}

export function updateParameter(doc: SpecDoc, loc: ParamLoc, value: Partial<ParameterSpec>, index: number): SpecDoc {
  return mutate(doc, (bu) => {
    const list = loc.scope === 'unit' ? bu.parameters : bu.workflows?.[loc.wfIndex]?.parameters
    if (list && list[index]) list[index] = { ...list[index], ...value }
  })
}

export function removeParameter(doc: SpecDoc, loc: ParamLoc, index: number): SpecDoc {
  return mutate(doc, (bu) => {
    const list = loc.scope === 'unit' ? bu.parameters : bu.workflows?.[loc.wfIndex]?.parameters
    if (list) list.splice(index, 1)
  })
}

export function addAsset(doc: SpecDoc, loc: AssetLoc, value: AssetSpec): SpecDoc {
  return mutate(doc, (bu) => {
    if (loc.scope === 'unit') {
      bu.assets = [...(bu.assets ?? []), value]
      return
    }
    if (loc.scope === 'workflow') {
      const wf = bu.workflows?.[loc.wfIndex]
      if (wf) wf.assets = [...(wf.assets ?? []), value]
      return
    }
    const task = bu.workflows?.[loc.wfIndex]?.tasks?.[loc.taskIndex]
    if (task) task.assets = [...(task.assets ?? []), value]
  })
}

export function updateAsset(doc: SpecDoc, loc: AssetLoc, value: Partial<AssetSpec>, index: number): SpecDoc {
  return mutate(doc, (bu) => {
    const list = assetList(bu, loc)
    if (list && list[index]) list[index] = { ...list[index], ...value }
  })
}

export function removeAsset(doc: SpecDoc, loc: AssetLoc, index: number): SpecDoc {
  return mutate(doc, (bu) => {
    const list = assetList(bu, loc)
    if (list) list.splice(index, 1)
  })
}

function assetList(bu: BusinessUnitSpec, loc: AssetLoc): AssetSpec[] | undefined {
  if (loc.scope === 'unit') return bu.assets
  if (loc.scope === 'workflow') return bu.workflows?.[loc.wfIndex]?.assets
  return bu.workflows?.[loc.wfIndex]?.tasks?.[loc.taskIndex]?.assets
}

export function addRole(doc: SpecDoc, value: RoleSpec): SpecDoc {
  return mutate(doc, (bu) => { bu.roles = [...(bu.roles ?? []), value] })
}

export function updateRole(doc: SpecDoc, index: number, value: Partial<RoleSpec>): SpecDoc {
  return mutate(doc, (bu) => {
    if (bu.roles?.[index]) bu.roles[index] = { ...bu.roles[index], ...value }
  })
}

export function removeRole(doc: SpecDoc, index: number): SpecDoc {
  return mutate(doc, (bu) => { bu.roles?.splice(index, 1) })
}

export function addWorkflow(doc: SpecDoc, value: WorkflowSpec): SpecDoc {
  return mutate(doc, (bu) => { bu.workflows = [...(bu.workflows ?? []), value] })
}

export function updateWorkflow(doc: SpecDoc, index: number, value: Partial<WorkflowSpec>): SpecDoc {
  return mutate(doc, (bu) => {
    if (bu.workflows?.[index]) bu.workflows[index] = { ...bu.workflows[index], ...value }
  })
}

export function removeWorkflow(doc: SpecDoc, index: number): SpecDoc {
  return mutate(doc, (bu) => { bu.workflows?.splice(index, 1) })
}

export function addTask(doc: SpecDoc, wfIndex: number, value: TaskSpec): SpecDoc {
  return mutate(doc, (bu) => {
    const wf = bu.workflows?.[wfIndex]
    if (wf) wf.tasks = [...(wf.tasks ?? []), value]
  })
}

export function updateTask(doc: SpecDoc, loc: TaskLoc, value: Partial<TaskSpec>): SpecDoc {
  return mutate(doc, (bu) => {
    const list = bu.workflows?.[loc.wfIndex]?.tasks
    if (list?.[loc.taskIndex]) list[loc.taskIndex] = { ...list[loc.taskIndex], ...value }
  })
}

export function removeTask(doc: SpecDoc, loc: TaskLoc): SpecDoc {
  return mutate(doc, (bu) => { bu.workflows?.[loc.wfIndex]?.tasks?.splice(loc.taskIndex, 1) })
}

export function addTransition(doc: SpecDoc, wfIndex: number, value: TransitionSpec): SpecDoc {
  return mutate(doc, (bu) => {
    const wf = bu.workflows?.[wfIndex]
    if (wf) wf.transitions = [...(wf.transitions ?? []), value]
  })
}

export function updateTransition(doc: SpecDoc, loc: TransitionLoc, value: Partial<TransitionSpec>): SpecDoc {
  return mutate(doc, (bu) => {
    const list = bu.workflows?.[loc.wfIndex]?.transitions
    if (list?.[loc.transitionIndex]) list[loc.transitionIndex] = { ...list[loc.transitionIndex], ...value }
  })
}

export function removeTransition(doc: SpecDoc, loc: TransitionLoc): SpecDoc {
  return mutate(doc, (bu) => { bu.workflows?.[loc.wfIndex]?.transitions?.splice(loc.transitionIndex, 1) })
}

// --- helpers -------------------------------------------------------------

/** uniqueID picks the first free `${prefix}${n}` so an added row never
 *  collides with an existing id. */
export function uniqueID(prefix: string, existing: string[]): string {
  const taken = new Set(existing)
  for (let n = 1; n < 10000; n += 1) {
    const id = `${prefix}${n}`
    if (!taken.has(id)) return id
  }
  return `${prefix}${Date.now()}`
}

/** sameSpec answers "is this draft the published version?". Key order must not
 *  matter: the two documents come from different code paths. */
export function sameSpec(a: unknown, b: unknown): boolean {
  return stable(a) === stable(b)
}

function stable(value: unknown): string {
  if (value === null || typeof value !== 'object') return JSON.stringify(value) ?? 'null'
  if (Array.isArray(value)) return `[${value.map(stable).join(',')}]`
  const obj = value as Record<string, unknown>
  const keys = Object.keys(obj).sort()
  return `{${keys.map((k) => `${JSON.stringify(k)}:${stable(obj[k])}`).join(',')}}`
}
