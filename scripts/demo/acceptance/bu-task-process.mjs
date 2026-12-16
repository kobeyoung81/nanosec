// The business-unit task panel is one panel with three jobs: a single-row
// toolbar, an instance list whose width a person can drag, and a cancelled
// instance that reads as stopped rather than as "not started".
//
//   node scripts/demo/acceptance/bu-task-process.mjs [--live]
//
// By default the business endpoints and the task-process read are stubbed in the
// browser: the entry is what this script guards, and a demo account with no
// finished run would otherwise skip the only check that matters. `--live` runs
// the same assertions against whatever the signed-in account really has (only the
// mobile history checks make sense there).
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const SHOTS = path.resolve(here, '../../../../../tmp/pw/shots')
const live = process.argv.includes('--live')

const RUN_ID = 'wf_mock'
const TASKS = ['R1', 'R2']

// Three instances, one per bucket, so a filter can be told apart from a count.
const RUNS = [
  {
    id: RUN_ID, bu_id: 'mock-bu', bu_name: 'Mock', workflow_id: 'mock-flow', workflow_name: '探针流程',
    state: 'completed', task: '已完成', code: 'done', done: TASKS.length, total: TASKS.length,
    started_at: '2026-12-08T00:00:00Z', ended_at: '2026-12-08T00:10:00Z',
  },
  {
    id: 'wf_mock_run', bu_id: 'mock-bu', bu_name: 'Mock', workflow_id: 'mock-flow', workflow_name: '探针流程',
    state: 'running', task: 'R1 需求', task_state: 'ready', code: 'ready', done: 0, total: 2,
    started_at: '2026-12-09T01:00:00Z',
  },
  {
    id: 'wf_mock_cancelled', bu_id: 'mock-bu', bu_name: 'Mock', workflow_id: 'mock-flow', workflow_name: '探针流程',
    state: 'cancelled', task: '—', task_state: '', code: 'done', done: 2, total: 5,
    started_at: '2026-11-20T00:30:00Z', ended_at: '2026-11-20T01:00:00Z',
  },
]
const COUNTS = { running: 1, completed: 1, cancelled: 1 }

const TASKS_BY_RUN = {
  [RUN_ID]: TASKS.map((key) => ({ key, state: 'completed' })),
  wf_mock_run: [
    { key: 'R1', state: 'ready' },
    { key: 'R2', state: 'pending' },
  ],
  wf_mock_cancelled: [
    { key: 'R1', state: 'completed' },
    { key: 'R2', state: 'skipped' },
  ],
}

function loadDemoEnv() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) return
  for (const file of [
    process.env.DEMO_ENV,
    process.env.HOME && path.resolve(process.env.HOME, 'tmp/pw/.env.demo'),
    path.resolve(here, '../../../../../tmp/pw/.env.demo'),
  ].filter(Boolean)) {
    if (!fs.existsSync(file)) continue
    for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
      const m = line.match(/^\s*([A-Z_]+)\s*=\s*(.*)\s*$/)
      if (m) process.env[m[1]] ??= m[2]
    }
    return
  }
}
loadDemoEnv()

const results = []
const check = (name, condition, detail) => {
  results.push({ name, ok: Boolean(condition) })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}

async function login() {
  const res = await fetch(`${BASE}/api/auth/v1/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email: process.env.DEMO_EMAIL, password: process.env.DEMO_PASSWORD }),
  })
  if (!res.ok) throw new Error(`login ${res.status}`)
  return (await res.json()).access_token
}

const json = (route, body) =>
  route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })

/** stubRuns answers the run list the way the service does: the filter narrows the
 *  rows, the counts do not depend on it. */
async function stubRuns(page, runs = RUNS, counts = COUNTS) {
  await page.route('**/api/v1/bu/runs*', (route) => {
    const url = new URL(route.request().url())
    const state = url.searchParams.get('state') || 'all'
    const q = (url.searchParams.get('q') || '').toLowerCase()
    const rows = runs
      .filter((r) => state === 'all' || r.state === state)
      .filter((r) => !q || r.id.toLowerCase().includes(q) || String(r.workflow_id).toLowerCase().includes(q))
    return json(route, { runs: rows, total: rows.length, counts })
  })
}

async function stub(page) {
  await stubRuns(page)
  for (const run of RUNS) {
    await page.route(`**/api/v1/bu/workflows/${run.id}*`, (route) => json(route, {
      workflow: { id: run.id, bu_id: 'mock-bu', workflow_id: 'mock-flow', state: run.state, started_at: run.started_at, ended_at: run.ended_at },
      tasks: TASKS_BY_RUN[run.id].map((t) => ({
        id: `${run.id}:${t.key}`,
        key: t.key,
        state: t.state,
        assignee: 'agent:demo',
        updated_at: '2026-12-08T00:05:00Z',
      })),
      version: { spec: { tasks: TASKS_BY_RUN[run.id].map((t) => ({ id: t.key, title: `任务 ${t.key}` })) } },
    }))
  }
  await page.route('**/api/user/v1/sessions/*', (route) => json(route, {
    session_id: 'bu:wf_mock:wf_mock:R1',
    agent_id: 'demo',
    message_count: 6,
    total: 6,
    before: 0,
    has_more: false,
    turn_running: false,
    updated_at: '2026-12-15T00:05:00Z',
    messages: JSON.stringify([
      { role: 'user', content: '做任务' },
      { role: 'thought', content: '先读任务简报', thought_elapsed_ms: 1200 },
      {
        role: 'assistant',
        tool_calls: [{ id: 'c1', name: 'read', arguments: '{"path":"a.md"}' }],
      },
      { role: 'tool', tool_call_id: 'c1', content: 'file body' },
      { role: 'assistant', content: '完成' },
    ]),
  }))
  // The transcript's live channel is the gateway socket; answer it locally so a
  // stubbed run never tries to reach a real gateway.
  await page.routeWebSocket(/\/ws\/agent\//, (ws) => {
    ws.send(JSON.stringify({
      type: 'ready', chat_id: 'wf_mock:wf_mock:R1', session_id: 'bu:wf_mock:wf_mock:R1',
    }))
  })
}

async function openPanel(ctx, panelQuery = 'business.tasks') {
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('input[type=email]', { timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForTimeout(2500)
  await page.goto(`${BASE}/agent?panel=${panelQuery}`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-bu-face="task-panel"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)
  return page
}

const listWidth = (page) => page.evaluate(() => {
  const list = document.querySelector('[data-bu-run-list]')
  return list ? Math.round(list.parentElement.getBoundingClientRect().width) : -1
})

const gridWidth = (page) => page.evaluate(() => {
  const handle = document.querySelector('[data-split-handle]')
  return handle && handle.parentElement ? Math.round(handle.parentElement.getBoundingClientRect().width) : -1
})

async function runMobile(browser) {
  const ctx = await browser.newContext({
    viewport: { width: 390, height: 844 },
    deviceScaleFactor: 3,
    isMobile: true,
    hasTouch: true,
    locale: 'zh-CN',
  })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()
  if (!live) await stub(page)

  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('input[type=email]', { timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForTimeout(2500)

  await page.goto(`${BASE}/agent?panel=business.tasks`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-bu-face="task-panel"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)

  await page.selectOption('select[data-run-filter="state"]', 'completed')
  await page.waitForTimeout(2500)

  const runs = page.locator('[data-run-id][data-run-state="completed"]')
  const runCount = await runs.count()
  check('手机任务面板有已完成的 run', runCount > 0, { runCount })
  if (runCount > 0) {
    await runs.first().click()
    await page.waitForSelector('[data-run-history]', { timeout: 30_000 })
    await page.waitForTimeout(800)

    const historyRows = page.locator('[data-run-history] [data-history-task]')
    const taskCount = await historyRows.count()
    const buttons = page.locator('[data-run-history] [data-history-task] [data-task-process-open]')
    const buttonCount = await buttons.count()
    check('已完成 run 的历史表有任务行', taskCount > 0, { taskCount })
    check('每个历史任务行都有「过程」入口', taskCount > 0 && buttonCount === taskCount, { taskCount, buttonCount })

    if (buttonCount > 0) {
      await buttons.first().click()
      await page.waitForSelector('[data-task-process]', { timeout: 20_000 })
      await page.waitForTimeout(1200)
      const rows = await page.locator('[data-task-process] [data-tool-group]').count()
      const drawer = await page.locator('[data-task-process]').first().evaluate((el) => {
        const box = el.getBoundingClientRect()
        return { width: Math.round(box.width), height: Math.round(box.height) }
      })
      check('过程抽屉可见', drawer.width > 0 && drawer.height > 0, drawer)
      check('过程抽屉有折叠组', rows > 0, { rows })
      const fold = page.locator('[data-task-process] [data-tool-group] button').first()
      const foldCount = await fold.count()
      check('过程抽屉有可折叠的思考/工具组', foldCount > 0, { foldCount })
      if (foldCount > 0) {
        await fold.click()
        await page.waitForTimeout(200)
        const expanded = await page.locator('[data-task-process] [data-tool-group-kind="tools"]').count()
        check('展开折叠组能看到工具块', expanded > 0, { expanded })
      }
      await page.screenshot({ path: path.join(SHOTS, 'bu-task-process-mobile.png'), fullPage: false })
      await page.locator('[data-task-process] button').first().click()
    }
  }

  // AC-3: the narrow panel keeps its single column and never scrolls sideways.
  const narrow = await page.evaluate(() => {
    const panel = document.querySelector('[data-bu-face="task-panel"]')
    const toolbar = panel && panel.firstElementChild
    const controls = toolbar
      ? [...toolbar.querySelectorAll('select[data-run-filter="state"], input[data-run-filter="q"], [data-bu-start]')]
      : []
    const viewport = { width: document.documentElement.clientWidth, height: document.documentElement.clientHeight }
    return {
      overflow: panel ? panel.scrollWidth - panel.clientWidth : -1,
      controls: controls.map((el) => {
        const box = el.getBoundingClientRect()
        return {
          width: Math.round(box.width),
          height: Math.round(box.height),
          inside: box.left >= 0 && box.top >= 0 && box.right <= viewport.width && box.bottom <= viewport.height,
        }
      }),
    }
  })
  check('AC-3 窄屏没有横向溢出', narrow.overflow === 0, narrow)
  check(
    'AC-3 工具条控件都在视口内且可见',
    narrow.controls.length === 3 && narrow.controls.every((c) => c.width > 0 && c.height > 0 && c.inside),
    narrow.controls,
  )

  await ctx.close()
}

async function runDesktop(browser) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: 'zh-CN' })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()
  if (!live) await stub(page)

  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('input[type=email]', { timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForTimeout(2500)
  await page.goto(`${BASE}/agent?panel=business.tasks`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-bu-face="task-panel"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)

  const toolbar = page.locator('[data-bu-face="task-panel"] > div:first-child')

  // AC-1: one row, no counters.
  const toolbarText = await toolbar.innerText()
  check('AC-1 顶栏不再打印运行中/已结束计数', !/运行中\s*\d+/.test(toolbarText) && !/已结束\s*\d+/.test(toolbarText), toolbarText.trim().slice(0, 80))
  const toolbarBox = await toolbar.boundingBox()
  check('AC-1 工具条高度不超过 48', Boolean(toolbarBox) && toolbarBox.height <= 48, toolbarBox && Math.round(toolbarBox.height))
  const tops = await page.evaluate(() => {
    const panel = document.querySelector('[data-bu-face="task-panel"]')
    const bar = panel && panel.firstElementChild
    if (!bar) return null
    const pick = (sel) => {
      const el = bar.querySelector(sel)
      if (!el) return null
      const box = el.getBoundingClientRect()
      return { top: Math.round(box.top), inside: el.closest('[data-bu-face="task-panel"] > div:first-child') !== null }
    }
    return { state: pick('select[data-run-filter="state"]'), q: pick('input[data-run-filter="q"]'), start: pick('[data-bu-start]') }
  })
  const rowTops = tops ? [tops.state, tops.q, tops.start] : [null, null, null]
  check(
    'AC-1 筛选、搜索、启动在同一行且同属工具条',
    rowTops.every((t) => t && t.inside) && Math.max(...rowTops.map((t) => t.top)) - Math.min(...rowTops.map((t) => t.top)) <= 4,
    rowTops,
  )

  // AC-4: the default list width.
  const defaultWidth = await listWidth(page)
  check('AC-4 列表默认宽 280（276–284）', defaultWidth >= 276 && defaultWidth <= 284, { defaultWidth })
  check('AC-4 列表不再固定 360', defaultWidth < 360, { defaultWidth })

  // AC-5: dragging.
  const dragBy = async (dx) => {
    const box = await page.locator('[data-split-handle]').boundingBox()
    if (!box) return
    const x = box.x + box.width / 2
    const y = box.y + box.height / 2
    await page.mouse.move(x, y)
    await page.mouse.down()
    await page.mouse.move(x + dx, y, { steps: 8 })
    await page.mouse.up()
    await page.waitForTimeout(150)
  }
  const container = await gridWidth(page)
  await dragBy(120)
  const wider = await listWidth(page)
  check('AC-5 拖 +120 后约 400', Math.abs(wider - 400) <= 8, { wider, container })
  await dragBy(1000)
  const widest = await listWidth(page)
  check('AC-5 拖到最右不超过容器一半', widest <= Math.floor(container / 2) + 1, { widest, half: Math.floor(container / 2) })
  await dragBy(-2000)
  const narrowest = await listWidth(page)
  check('AC-5 拖到最左为 220', narrowest === 220, { narrowest })

  // AC-6: keyboard and double-click, then a reload keeps the width.
  await page.locator('[data-split-handle]').focus()
  const before = await listWidth(page)
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('ArrowRight')
  await page.waitForTimeout(150)
  const stepped = await listWidth(page)
  check('AC-6 方向键步进 16', Math.abs(stepped - (before + 32)) <= 1, { before, stepped })
  await page.keyboard.press('Home')
  await page.waitForTimeout(150)
  check('AC-6 Home 回到 220', (await listWidth(page)) === 220)
  await page.keyboard.press('End')
  await page.waitForTimeout(150)
  const atEnd = await listWidth(page)
  check('AC-6 End 到容器一半', Math.abs(atEnd - Math.floor(container / 2)) <= 2, { atEnd, half: Math.floor(container / 2) })
  await page.locator('[data-split-handle]').dblclick()
  await page.waitForTimeout(150)
  check('AC-6 双击复位 280', (await listWidth(page)) === 280)
  await page.reload({ waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-bu-face="task-panel"]', { timeout: 45_000 })
  await page.waitForTimeout(1500)
  check('AC-6 刷新后仍是 280', (await listWidth(page)) === 280)

  // AC-7: the cancelled instance belongs to its own filter.
  await page.waitForSelector('[data-run-id]', { timeout: 30_000 })
  await page.selectOption('select[data-run-filter="state"]', 'running')
  await page.waitForTimeout(1200)
  const cancelledWhileRunning = await page.locator('[data-run-id="wf_mock_cancelled"]').count()
  await page.selectOption('select[data-run-filter="state"]', 'cancelled')
  await page.waitForTimeout(1200)
  const cancelledUnderFilter = await page.locator('[data-run-id="wf_mock_cancelled"]').count()
  check('AC-7 运行中不含已叫停', cancelledWhileRunning === 0, { cancelledWhileRunning })
  check('AC-7 已叫停筛选命中一条', cancelledUnderFilter === 1, { cancelledUnderFilter })

  // AC-8: the row reads as stopped, not as "not started".
  const cancelledText = await page.locator('[data-run-id="wf_mock_cancelled"]').innerText()
  check('AC-8 徽标为已叫停', cancelledText.includes('已叫停'), cancelledText.replace(/\n/g, ' | '))
  check('AC-8 不出现「未激活」', !cancelledText.includes('未激活'), cancelledText.replace(/\n/g, ' | '))
  check('AC-8 副行显示完成 2/5', /完成\s*2\/5/.test(cancelledText), cancelledText.replace(/\n/g, ' | '))

  // AC-9: cancelled opens the read-only history, without the task strip.
  await page.locator('[data-run-id="wf_mock_cancelled"]').click()
  await page.waitForSelector('[data-run-history]', { timeout: 30_000 })
  await page.waitForTimeout(600)
  const historyText = await page.locator('[data-run-history]').innerText()
  check('AC-9 已叫停打开历史表', (await page.locator('[data-run-history]').count()) === 1)
  check('AC-9 不渲染任务条', (await page.locator('[data-task-strip]').count()) === 0)
  check('AC-9 历史表不出现「未激活」', !historyText.includes('未激活'), historyText.replace(/\n/g, ' | ').slice(0, 120))
  check('AC-9 未完成的任务显示已跳过', historyText.includes('已跳过'), historyText.replace(/\n/g, ' | ').slice(0, 120))

  // AC-10: the counts come from the service, and a bogus filter means all.
  const answers = await page.evaluate(async () => {
    const token = localStorage.getItem('nanosec.portal.token') || ''
    const out = {}
    for (const state of ['all', 'running', 'completed', 'cancelled', 'bogus']) {
      const res = await fetch(`/api/v1/bu/runs?state=${state}&limit=20`, {
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      })
      const body = await res.json()
      out[state] = { total: body.total, counts: body.counts, states: (body.runs || []).map((r) => r.state) }
    }
    return out
  })
  const countsOk = (c) => c && c.running === 1 && c.completed === 1 && c.cancelled === 1
  check('AC-10 state=all 返回三个桶', answers.all && answers.all.total === 3 && countsOk(answers.all.counts), answers.all)
  check('AC-10 state=running 只有运行中', answers.running && answers.running.total === 1 && answers.running.states.every((s) => s !== 'completed' && s !== 'cancelled'), answers.running)
  check('AC-10 state=cancelled 只有已叫停', answers.cancelled && answers.cancelled.total === 1 && answers.cancelled.states.every((s) => s === 'cancelled'), answers.cancelled)
  check('AC-10 state=bogus 等于全部', answers.bogus && answers.bogus.total === 3, answers.bogus)

  // AC-2: the filter and the search narrow the list, and clear restores it.
  await page.selectOption('select[data-run-filter="state"]', 'completed')
  await page.waitForTimeout(1200)
  const completedStates = await page.locator('[data-run-id]').evaluateAll((els) => els.map((el) => el.getAttribute('data-run-state')))
  check('AC-2 已结束筛选只剩已结束', completedStates.length === 1 && completedStates.every((s) => s === 'completed'), completedStates)
  await page.selectOption('select[data-run-filter="state"]', 'all')
  await page.waitForTimeout(1200)
  await page.locator('input[data-run-filter="q"]').fill('wf_mock_c')
  await page.keyboard.press('Enter')
  await page.waitForTimeout(1200)
  const searched = await page.locator('[data-run-id]').evaluateAll((els) => els.map((el) => el.getAttribute('data-run-id')))
  check('AC-2 搜索命中一条', searched.length === 1 && searched[0] === 'wf_mock_cancelled', searched)
  await page.locator('input[data-run-filter="q"]').fill('no-such-run')
  await page.keyboard.press('Enter')
  await page.waitForTimeout(1200)
  const noMatch = await page.locator('[data-bu-run-list]').innerText()
  check('AC-2 无匹配时给出空态', noMatch.includes('没有符合条件的实例'), noMatch.replace(/\n/g, ' | ').slice(0, 120))
  await page.locator('[data-bu-run-list] button', { hasText: '清空筛选' }).first().click()
  await page.waitForTimeout(1200)
  const clearedState = await page.locator('select[data-run-filter="state"]').inputValue()
  const clearedQuery = await page.locator('input[data-run-filter="q"]').inputValue()
  check('AC-2 清空筛选回到运行中并清空输入', clearedState === 'running' && clearedQuery === '', { clearedState, clearedQuery })

  // AC-11: with only cancelled history the panel falls back to it, and with no
  // instances at all it keeps the "never started" copy.
  await page.unroute('**/api/v1/bu/runs*')
  await stubRuns(page, [RUNS[2]], { running: 0, completed: 0, cancelled: 1 })
  await page.reload({ waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-bu-face="task-panel"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)
  const fallbackText = await page.locator('[data-bu-face="task-panel"]').innerText()
  const fallbackFilterValue = await page.locator('select[data-run-filter="state"]').inputValue()
  check('AC-11 只有已叫停时不显示「现在没有在跑」', !fallbackText.includes('现在没有在跑的工作流'), { fallbackFilterValue })
  check('AC-11 筛选自动落到已叫停', fallbackFilterValue === 'cancelled', { fallbackFilterValue })
  check('AC-11 列表里列出该条', (await page.locator('[data-run-id="wf_mock_cancelled"]').count()) === 1)

  await page.unroute('**/api/v1/bu/runs*')
  await stubRuns(page, [], { running: 0, completed: 0, cancelled: 0 })
  await page.reload({ waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-bu-face="task-panel"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)
  const emptyText = await page.locator('[data-bu-face="task-panel"]').innerText()
  check('AC-11 从未启动时保留空态文案', emptyText.includes('从未启动') || emptyText.includes('还没有启动过'), emptyText.replace(/\n/g, ' | ').slice(0, 120))

  await page.screenshot({ path: path.join(SHOTS, 'bu-task-process-desktop.png'), fullPage: false })
  await ctx.close()
}

await login()
fs.mkdirSync(SHOTS, { recursive: true })

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  await runMobile(browser)
  if (!live) await runDesktop(browser)
} catch (err) {
  check(`bu-task-process — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

const failed = results.filter((r) => !r.ok).length
console.log(`${failed === 0 ? 'ok  ' : 'FAIL'} bu-task-process checks=${results.length} mode=${live ? 'live' : 'stub'}`)
process.exit(failed === 0 ? 0 : 1)
