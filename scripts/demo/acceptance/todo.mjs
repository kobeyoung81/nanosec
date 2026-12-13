// Acceptance: the business-unit backlog (bu_todo) on the real dev deployment.
//
//   node scripts/demo/acceptance/todo.mjs            # the UI checks + the API chains
//   node scripts/demo/acceptance/todo.mjs --perf     # also the NFR-1 20-cold-start sample
//
// The script is the thing under test's user: it opens /business/todos in a real
// browser, adds through the form the page shows, and drives the state machine
// over the same HTTP routes the page uses. Every section exits non-zero on the
// first failure of its own judgement; nothing is inferred from a screenshot.
//
// Env: DEMO_BASE_URL (default https://devnanosec.kobeyoung81.cn),
//      DEMO_EMAIL / DEMO_PASSWORD (the demo account that owns a business unit),
//      TODO_UNIT (bu_id to use; default: the first unit the account owns),
//      PLAYWRIGHT_BROWSERS_PATH (chromium-1148 install).
import { chromium } from 'playwright'

import { token } from '../lib/api.mjs'
import { login } from '../lib/browser.mjs'

const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const EMAIL = process.env.DEMO_EMAIL || 'demo.zh@nanosec.dev'
const PASSWORD = process.env.DEMO_PASSWORD || ''
const PERF = process.argv.includes('--perf')
const STAMP = Date.now().toString(36)

const results = []
const check = (name, ok, detail) => {
  results.push({ name, ok: Boolean(ok) })
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}

function must(name, ok, detail) {
  check(name, ok, detail)
  if (!ok) throw new Error(name)
}

// ---- HTTP -----------------------------------------------------------------

let access = ''
const todo = (org, bu) => ({
  list: (query = '') => call('GET', `/api/v1/bu/todos?org_id=${encodeURIComponent(org)}&bu_id=${encodeURIComponent(bu)}${query}`),
  create: (input) => call('POST', '/api/v1/bu/todos', { org_id: org, bu_id: bu, ...input }),
  get: (id) => call('GET', `/api/v1/bu/todos/${encodeURIComponent(id)}`),
  // The edit contract needs the version the caller read (FR-3). The script is a
  // client like any other: it reads the row, then submits that rev.
  patch: async (id, body) => {
    const input = { ...body }
    if (input.rev === undefined) {
      const fresh = await call('GET', `/api/v1/bu/todos/${encodeURIComponent(id)}`)
      input.rev = fresh.json?.rev
    }
    return call('PATCH', `/api/v1/bu/todos/${encodeURIComponent(id)}`, input)
  },
  del: (id) => call('DELETE', `/api/v1/bu/todos/${encodeURIComponent(id)}`),
  act: (id, action, body = {}) => call('POST', `/api/v1/bu/todos/${encodeURIComponent(id)}/${action}`, body),
  history: (id) => call('GET', `/api/v1/bu/todos/${encodeURIComponent(id)}/history`),
  byNumber: (n) => call('GET', `/api/v1/bu/todos/by-number/${n}?org_id=${encodeURIComponent(org)}&bu_id=${encodeURIComponent(bu)}`),
  stats: () => call('GET', `/api/v1/bu/todos/stats?org_id=${encodeURIComponent(org)}&bu_id=${encodeURIComponent(bu)}`),
  members: () => call('GET', `/api/v1/bu/todo-members?org_id=${encodeURIComponent(org)}&bu_id=${encodeURIComponent(bu)}`),
  addMember: (principal) => call('POST', '/api/v1/bu/todo-members', { org_id: org, bu_id: bu, principal }),
  removeMember: (principal) => call('DELETE', `/api/v1/bu/todo-members/${encodeURIComponent(principal)}?org_id=${encodeURIComponent(org)}&bu_id=${encodeURIComponent(bu)}`),
})

async function call(method, path, body) {
  const res = await fetch(BASE + path, {
    method,
    headers: { authorization: `Bearer ${access}`, ...(body ? { 'content-type': 'application/json' } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  let json = null
  try { json = text ? JSON.parse(text) : null } catch { /* html error page */ }
  return { status: res.status, ok: res.ok, json, text }
}

const codeOf = (r) => r.json?.code || r.json?.error?.code || ''

// ---- setup ----------------------------------------------------------------

const auth = await token(BASE, EMAIL, PASSWORD)
access = auth.access_token
const unitsRes = await call('GET', '/api/v1/bu/todos/units')
must('units route answers 200', unitsRes.status === 200, { status: unitsRes.status, body: unitsRes.text.slice(0, 160) })
const units = unitsRes.json?.units || []
must('account owns at least one unit', units.length > 0, units.map((u) => `${u.bu_id}:${u.role}`))
const unit = process.env.TODO_UNIT
  ? units.find((u) => u.bu_id === process.env.TODO_UNIT)
  : units.find((u) => u.role === 'owner') || units[0]
must('a unit is usable', Boolean(unit), { wanted: process.env.TODO_UNIT, have: units.map((u) => u.bu_id) })
const A = todo(unit.org_id, unit.bu_id)
console.log(`unit ${unit.org_id}/${unit.bu_id} role=${unit.role}`)

const tag = (s) => `${s} ${STAMP}`

// Everything this run makes is titled with the run stamp, so the list checks
// below can tell their own rows from the unit's older backlog.
const made = []
async function create(title, problem, extra = {}) {
  const r = await A.create({ title: tag(title), problem, ...extra })
  if (!r.ok) throw new Error(`create ${title}: ${r.status} ${r.text.slice(0, 200)}`)
  made.push(r.json)
  return r.json
}

// ---- AC-1 / AC-2 / AC-5: the form ----------------------------------------

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
// The shell takes its language from the browser unless a preference is stored;
// this account's assertions are the zh-CN strings, so store the preference
// before the first document loads.
await page.addInitScript(() => {
  try { localStorage.setItem('nanoportal.lang', 'zh-CN') } catch { /* private mode */ }
})
const pageErrors = []
page.on('pageerror', (e) => pageErrors.push(e.message))
await login(page, BASE, EMAIL, PASSWORD)
await page.goto(`${BASE}/business/todos`, { waitUntil: 'domcontentloaded' })
let uiOk = true
try {
  await page.waitForSelector('[data-todo-page]', { timeout: 20000 })
} catch {
  uiOk = false
  const url = page.url()
  check('待办页面可达', false, { url, hint: 'portal 拒绝 business 插件 manifest 时整块插件不加载，页面会落回 /agent' })
}
// The demo account owns several units; pick the one this run works on.
if (uiOk) {
const unitButton = page.getByRole('button', { name: new RegExp(unit.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) })
if (await unitButton.count()) await unitButton.first().click()
await page.waitForSelector('form', { timeout: 20000 })

const titleInput = page.getByLabel('标题', { exact: true })
const problemInput = page.getByLabel('问题', { exact: true })
async function addThroughForm(title, problem, { type, source, assignee, details } = {}) {
  if (type || source || assignee || details) {
    await page.getByRole('button', { name: '补充类型、来源与经办人' }).click()
  }
  await titleInput.fill(title)
  await problemInput.fill(problem)
  if (type) await page.getByLabel('类型', { exact: true }).fill(type)
  if (source) await page.getByLabel('来源', { exact: true }).fill(source)
  if (assignee) await page.getByLabel('经办人', { exact: true }).fill(assignee)
  if (details) await page.getByLabel('说明', { exact: true }).fill(details)
  await page.getByRole('button', { name: '添加', exact: true }).click()
}

// AC-2: the form refuses an empty title before it reaches the server.
await problemInput.fill('只有问题没有标题')
const addButton = page.getByRole('button', { name: '添加', exact: true })
const disabledBefore = await addButton.isDisabled()
const countBefore = (await A.list('&limit=200')).json?.total
await titleInput.fill('   ')
const disabledBlank = await addButton.isDisabled()
const countAfter = (await A.list('&limit=200')).json?.total
check('AC-2 空标题被挡住，列表条数不变', disabledBefore && disabledBlank && countBefore === countAfter, { disabledBlank, countBefore, countAfter })
await titleInput.fill('')
await problemInput.fill('')

// AC-1: quick add takes a title and a problem and nothing else.
const quickTitle = tag('导出账单缺少币种')
await addThroughForm(quickTitle, '客户导出后币种为空')
await page.getByRole('button', { name: new RegExp(quickTitle.slice(0, 24).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) }).first().waitFor({ timeout: 15000 })
const listAfterQuick = await A.list('&limit=200')
const quickRow = (listAfterQuick.json?.todos || []).find((t) => t.title === quickTitle)
must('AC-1 快速添加出现在列表且为待分诊', Boolean(quickRow) && quickRow.status === 'triage', quickRow && quickRow.status)
check('AC-1 类型/来源/经办人为空', !quickRow.type && !quickRow.source && !quickRow.assignee, quickRow)

// AC-5: the full form round-trips, with the creator as the assignee.
const fullTitle = tag('完整表单回显')
await addThroughForm(fullTitle, '完整表单的每一个字段都要回显', {
  type: '缺陷', source: '客户反馈', assignee: unit.org_id, details: '二十个字的补充说明用于回显检查',
})
await page.waitForTimeout(800)
const fullRow = ((await A.list('&limit=200')).json?.todos || []).find((t) => t.title === fullTitle)
must('AC-5 完整表单保存', Boolean(fullRow), fullRow)
check('AC-5 字段回显一致', fullRow.type === '缺陷' && fullRow.source === '客户反馈' && fullRow.assignee === unit.org_id && fullRow.details.length > 0, {
  type: fullRow.type, source: fullRow.source, assignee: fullRow.assignee, details: fullRow.details,
})

} // uiOk
// ---- AC-6 / AC-7: edit and delete ----------------------------------------

const editRow = await create('编辑留痕', '改标题要留一条编辑记录')
const edited = await A.patch(editRow.id, { title: tag('编辑后的标题') })
must('AC-6 编辑成功', edited.ok && edited.json.title === tag('编辑后的标题'), edited.status)
const editHistory = await A.history(editRow.id)
const editChanges = (editHistory.json?.changes || editHistory.json?.history || []).filter((c) => c.kind === 'edit')
const editChange = editChanges[editChanges.length - 1]
check('AC-6 变更记录含编辑与操作者', editChanges.length >= 1 && Boolean(editChange?.actor) && Boolean(editChange?.at), editChange)

const deleteRow = await create('删除可追溯', '删除后列表看不到，历史还在')
const deleteNumber = deleteRow.number
const deleted = await A.del(deleteRow.id)
must('AC-7 删除成功', deleted.ok, deleted.status)
const afterDelete = await A.list('&limit=200&q=' + encodeURIComponent(deleteRow.title))
const inList = (afterDelete.json?.todos || []).some((t) => t.id === deleteRow.id)
// A deleted row is gone from the list, but its number still answers with the
// change record (created + deleted, with actor and time). The view carries the
// row itself, so the records are on change_log, not under a wrapper.
const historyAfterDelete = await A.byNumber(deleteNumber)
const histChanges = historyAfterDelete.json?.change_log || historyAfterDelete.json?.changes || []
check('AC-7 列表与搜索不再返回，按编号仍可追溯', !inList && historyAfterDelete.ok && histChanges.length >= 2, { inList, status: historyAfterDelete.status, changes: histChanges.length })

// ---- AC-8 / AC-10 / AC-12: the state machine -----------------------------

async function triageThen(t, action, body) {
  const triage = await A.act(t.id, 'triage', {})
  if (!triage.ok) return { ok: false, where: 'triage', r: triage }
  return { ok: true, r: await A.act(t.id, action, body) }
}

const target = await create('合并目标', '被合并的目标')
const a = await create('决定链-可排期', '自行分诊后选可排期')
const b1 = await create('决定链-暂缓', '暂缓需要原因与复看条件')
const b2 = await create('决定链-不做', '不做需要原因')
const b3 = await create('决定链-合并', '合并需要目标与理由')
await triageThen(a, 'schedule', {})
await triageThen(b1, 'defer', { reason: '等客户确认', review_condition: '客户回信后' })
await triageThen(b2, 'decline', { reason: '不在本批范围' })
await triageThen(b3, 'merge', { target_number: target.number, rationale: '与目标重复' })
const statusOf = async (t) => (await A.get(t.id)).json?.status
const st = { a: await statusOf(a), b1: await statusOf(b1), b2: await statusOf(b2), b3: await statusOf(b3) }
check('AC-8 四条决定链到达 可排期/暂缓/不做/已合并', st.a === 'schedulable' && st.b1 === 'deferred' && st.b2 === 'declined' && st.b3 === 'merged', st)
const mergeHist = await A.history(b3.id)
const merged = (mergeHist.json?.changes || []).find((c) => c.kind === 'decision' && c.detail?.target_number)
check('AC-8 合并记录含目标编号与理由', Boolean(merged?.detail?.target_number), merged?.detail)

// FR-3 names the edges; everything else must be refused without moving rev or
// the record. (triaged -> merge is a declared edge, so it is not a candidate.)
const illegalRow = await create('非法流转', '三种非法边都要拒绝')
const illegalBefore = (await A.history(illegalRow.id)).json?.changes?.length ?? 0
const illegal = []
illegal.push(await A.act(illegalRow.id, 'schedule', {})) // triage -> schedulable: not an edge
illegal.push(await A.act(b3.id, 'schedule', {})) // merged -> schedulable: no way back
illegal.push(await A.act(b2.id, 'review', {})) // declined -> reviewed: not an edge
const illegalAfter = (await A.history(illegalRow.id)).json?.changes?.length ?? 0
const mergedAfter = (await A.get(b3.id)).json?.status
check(
  'AC-10 非法流转被拒且记录条数不变',
  illegal.every((r) => r.status === 409 || r.status === 422) && illegalBefore === illegalAfter && mergedAfter === 'merged',
  { codes: illegal.map((r) => [r.status, codeOf(r)]), before: illegalBefore, after: illegalAfter, merged: mergedAfter },
)

const deferNoCond = await create('暂缓缺复看条件', '只填原因应被拒')
await A.act(deferNoCond.id, 'triage', {})
const deferBad = await A.act(deferNoCond.id, 'defer', { reason: '只填原因' })
const deferStatus = (await A.get(deferNoCond.id)).json?.status
check('AC-18 暂缓缺复看条件被拒且状态不变', deferBad.status === 422 && deferStatus === 'triaged', { status: deferBad.status, code: codeOf(deferBad), deferStatus })

const declineNoReason = await create('不做缺原因', '空原因应被拒')
await A.act(declineNoReason.id, 'triage', {})
const declineBad = await A.act(declineNoReason.id, 'decline', {})
check('AC-19 不做缺原因被拒', declineBad.status === 422, { status: declineBad.status, code: codeOf(declineBad) })

const reopenNoReason = await A.act(b1.id, 'reopen', {})
const reopenWithReason = await A.act(b1.id, 'reopen', { reason: '客户回信了' })
const reopened = await A.get(b1.id)
check('AC-12 重开必须写原因并回到待分诊', reopenNoReason.status === 422 && reopenWithReason.ok && reopened.json?.status === 'triage', {
  noReason: reopenNoReason.status, withReason: reopenWithReason.status, status: reopened.json?.status,
})

// ---- AC-49 / AC-50: statistics -------------------------------------------

const statsRes = await A.stats()
const stats = statsRes.json || {}
const dims = ['by_status', 'by_type', 'by_source', 'by_assignee']
const dimSums = dims.map((key) => Object.values(stats[key] || {}).reduce((a, n) => a + n, 0))
check(
  'AC-49 统计接口可用且四维都有计数',
  statsRes.status === 200 && typeof stats.total === 'number' && dims.every((key) => stats[key] && Object.keys(stats[key]).length > 0),
  { status: statsRes.status, total: stats.total, dims: dims.map((key) => Object.keys(stats[key] || {}).length) },
)
// The statistics count every un-deleted row (archived included); the list under
// the same filter must agree, and no dimension may count more rows than exist.
const allRows = await A.list('&limit=200&archived=include')
const allTotal = allRows.json?.total
check(
  'AC-50 统计总数等于同条件列表总数且各维合计不超过总数',
  stats.total === allTotal && dimSums.every((n) => n === stats.total),
  { statsTotal: stats.total, listTotal: allTotal, dimSums },
)

// ---- AC-51 / AC-52 / AC-53: search, filters, empty state -----------------

const searchRow = await create('Export 缺币种', '导出时货币代码为空')
await A.act(searchRow.id, 'triage', {})
await A.act(searchRow.id, 'defer', { reason: '等发布线', review_condition: '币种字段进入发布线' })
const hits = {}
for (const [label, q] of [['export', 'export'], ['缺币种', '  缺币种  '], ['货币代码', '货币代码'], ['发布线', '发布线']]) {
  const r = await A.list('&limit=200&q=' + encodeURIComponent(q))
  hits[label] = (r.json?.todos || []).some((t) => t.id === searchRow.id)
}
check('AC-51 搜索命中标题/正文/复看条件', Object.values(hits).every(Boolean), hits)

const schedRows = []
for (const name of ['筛选A', '筛选B', '筛选C', '筛选D']) {
  const t = await create(name, '组合筛选取交集')
  await A.act(t.id, 'triage', {})
  await A.act(t.id, 'schedule', {})
  schedRows.push(t)
}
await A.patch(schedRows[0].id, { assignee: unit.org_id })
const stateFilter = await A.list('&limit=200&state=schedulable')
const stateAndAssignee = await A.list(`&limit=200&state=schedulable&assignee=${encodeURIComponent(unit.org_id)}`)
check('AC-52 组合筛选取交集', stateFilter.ok && stateAndAssignee.ok && (stateAndAssignee.json?.todos || []).length <= (stateFilter.json?.todos || []).length, {
  schedulable: stateFilter.json?.total, withAssignee: stateAndAssignee.json?.total,
})

if (uiOk) {
  await page.reload({ waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-todo-page]', { timeout: 30000 })
  const searchBox = page.getByPlaceholder('搜索标题、问题与复看条件')
  await searchBox.fill('没有这种待办-' + STAMP)
  await page.waitForTimeout(1200)
  const emptyText = await page.locator('[data-todo-page]').innerText()
  check('AC-53 空结果有提示与清除入口', emptyText.includes('还没有待办') || emptyText.includes('无匹配'), emptyText.slice(0, 200))
} else {
  check('AC-53 空结果有提示与清除入口', false, '页面不可达，未执行')
}

// ---- AC-39: restricted rows are invisible to an ordinary member ----------

const memberEmail = `accept.todo.member.${STAMP}@nanosec.dev`
await fetch(`${BASE}/api/v1/auth/register`, {
  method: 'POST', headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ email: memberEmail, password: `Accept-${STAMP}-2026`, display_name: `待办成员 ${STAMP}` }),
})
const memberAuth = await token(BASE, memberEmail, `Accept-${STAMP}-2026`)
const memberID = `u:${JSON.parse(Buffer.from(memberAuth.access_token.split('.')[1], 'base64url').toString()).sub}`
await A.addMember(memberID)
const restricted = await create('受限待办', '普通成员看不到这条')
await A.act(restricted.id, 'restrict', { restricted: true })
const asMember = async (path) => {
  const res = await fetch(BASE + path, { headers: { authorization: `Bearer ${memberAuth.access_token}` } })
  return { status: res.status, text: await res.text() }
}
const memberList = await asMember(`/api/v1/bu/todos?org_id=${encodeURIComponent(unit.org_id)}&bu_id=${encodeURIComponent(unit.bu_id)}&limit=200`)
const memberSearch = await asMember(`/api/v1/bu/todos?org_id=${encodeURIComponent(unit.org_id)}&bu_id=${encodeURIComponent(unit.bu_id)}&limit=200&q=${encodeURIComponent(restricted.title)}`)
const memberDirect = await asMember(`/api/v1/bu/todos/${encodeURIComponent(restricted.id)}`)
const memberHistory = await asMember(`/api/v1/bu/todos/${encodeURIComponent(restricted.id)}/history`)
const leaks = [memberList, memberSearch].some((r) => r.text.includes(restricted.title))
check('AC-39 受限条对普通成员四入口不可见且不泄露标题', !leaks && memberDirect.status === 404 && memberHistory.status === 404, {
  leaks, direct: memberDirect.status, history: memberHistory.status,
})
await A.removeMember(memberID)

// ---- NFR-2: one winner, one status change --------------------------------

const raceRow = await create('并发决定', '同一时刻两个决定只有一个成功')
await A.act(raceRow.id, 'triage', {})
const [r1, r2] = await Promise.all([A.act(raceRow.id, 'schedule', {}), A.act(raceRow.id, 'defer', { reason: '并发', review_condition: 'x' })])
const winners = [r1, r2].filter((r) => r.ok).length
const raceHist = await A.history(raceRow.id)
const statusChanges = (raceHist.json?.changes || []).filter((c) => c.kind === 'status')
check('NFR-2 并发决定只成功一个且只有一条状态变更', winners === 1 && statusChanges.length === 2, { winners, codes: [codeOf(r1), codeOf(r2)], statusChanges: statusChanges.length })

// ---- NFR-1: 20 cold starts (opt-in) --------------------------------------
if (PERF) {
  const samples = []
  for (let i = 0; i < 20; i++) {
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } })
    const p = await ctx.newPage()
    await login(p, BASE, EMAIL, PASSWORD)
    const started = Date.now()
    await p.goto(`${BASE}/business/todos`, { waitUntil: 'domcontentloaded' })
    await p.waitForSelector('[data-todo-page] li', { timeout: 30000 })
    samples.push(Date.now() - started)
    await ctx.close()
  }
  samples.sort((x, y) => x - y)
  const p95 = samples[Math.min(samples.length - 1, Math.floor(samples.length * 0.95))]
  console.log(`NFR-1 cold start ms p50=${samples[9]} p95=${p95} samples=${samples.join(',')}`)
  check('NFR-1 首屏 P95 ≤ 2000ms', p95 <= 2000, { p95 })
}

// ---- summary --------------------------------------------------------------

check('页面无 JS 报错', pageErrors.length === 0, pageErrors.slice(0, 3))
await browser.close()

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks passed`)
if (failed.length) {
  console.log('failed: ' + failed.map((r) => r.name).join(' | '))
  process.exit(1)
}
