// The sidebar's inline conversation list, after the 2026-12-01 rework:
//
//   1. clicking an agent opens a NEW conversation (the tab reads 新对话);
//   2. the expanded list's first row is 新会话;
//   3. "查看全部会话" grows the same list in place (URL untouched);
//   4. the row's "…" menu deletes that conversation.
//
//   node scripts/demo/acceptance/inline-sessions.mjs
//
// The row's "…" delete is destructive: it archives a real conversation of the
// demo account. It therefore runs only with `--delete`, so a suite that runs on
// every deploy does not slowly eat the demo's history; run it by hand to check
// that path.
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const DESTRUCTIVE = process.argv.includes('--delete')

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

// The busiest agent: "show all" needs more rows than the head renders.
const token = await login()
const mine = await fetch(`${BASE}/api/user/v1/me/agents`, {
  headers: { authorization: `Bearer ${token}` },
}).then((r) => r.json())
const agent = (Array.isArray(mine) ? mine : []).sort(
  (a, b) => (b.session_count ?? 0) - (a.session_count ?? 0),
)[0]
if (!agent || (agent.session_count ?? 0) < 5) {
  console.log(`FAIL no agent with enough conversations on the demo account — ${JSON.stringify(agent)}`)
  process.exit(1)
}
console.log(`     agent=${agent.id} sessions=${agent.session_count}`)

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('input[type=email]', { timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForSelector(`[data-agent-row="${agent.id}"]`, { timeout: 45_000 })
  await page.waitForTimeout(2000)

  // 1. clicking the row starts a new conversation. The row's first button is the
  // drag grip; the row's own button carries data-agent-select.
  await page.locator(`[data-agent-select="${agent.id}"]`).click()
  // The workbench keeps every panel mounted, so a plain selector finds the
  // hidden chat panel too; wait for the one that is actually on screen.
  await page.locator('[data-composer-input]:visible').first().waitFor({ timeout: 30_000 })
  await page.waitForTimeout(1200)
  // innerText is visibility-aware, so this only counts what the user can read.
  const visibleText = await page.locator('body').innerText()
  check('点智能体后默认是新会话', /新对话|New conversation/.test(visibleText), {
    sample: visibleText.split('\n').filter((line) => /新对话|New conversation/.test(line)).slice(0, 3),
  })

  // 2. the expansion's first row is "new conversation".
  const urlBefore = page.url()
  await page.locator(`[data-agent-expand="${agent.id}"]`).click()
  await page.locator('[data-inline-sessions]').first().waitFor({ timeout: 20_000 })
  await page.waitForTimeout(1200)
  const firstRowIsNew = await page
    .locator('[data-inline-sessions] > *')
    .first()
    .evaluate((el) => el.hasAttribute('data-inline-new'))
  check('展开列表第一行是新会话', firstRowIsNew)

  // 3. "show all" grows the list in place: no navigation, and the list switches
  // from the capped head to everything it has loaded. The demo account's agents
  // hold at most three conversations each, so growth is asserted when the data
  // allows it and the switch itself is asserted always.
  const headRows = await page.locator('[data-inline-sessions]').first().locator('[data-inline-session]').count()
  const modeBefore = await page.locator('[data-inline-sessions]').first().getAttribute('data-inline-expanded')
  await page.locator('[data-inline-show-all]').first().click()
  await page.waitForTimeout(1500)
  const allRows = await page.locator('[data-inline-sessions]').first().locator('[data-inline-session]').count()
  const modeAfter = await page.locator('[data-inline-sessions]').first().getAttribute('data-inline-expanded')
  check('查看全部会话切到「全部」且就地展开', modeBefore === 'head' && modeAfter === 'all', { modeBefore, modeAfter })
  check('没有跳走（URL 不变）', page.url() === urlBefore, { before: urlBefore.slice(-40), after: page.url().slice(-40) })
  if (agent.session_count > 3) {
    check('条目只增不减', allRows >= headRows, { headRows, allRows })
  }

  // 4. the row menu deletes one conversation (the oldest row). Destructive, so
  // it is opt-in: a repeatable suite must not consume the demo's history.
  let afterDelete = allRows
  if (!DESTRUCTIVE) {
    console.log('skip 行内删除（加 --delete 才跑：它会真的归档一条会话）')
    console.log(`${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} inline-sessions head=${headRows} all=${allRows} (delete skipped)`)
    process.exit(results.every((r) => r.ok) ? 0 : 1)
  }
  const victimId = await page
    .locator('[data-inline-sessions]')
    .first()
    .locator('[data-inline-session]')
    .last()
    .getAttribute('data-inline-session')
  await page.locator('[data-inline-sessions]').first().locator('[data-inline-session-menu]').last().click()
  await page.waitForSelector('[data-inline-session-delete]', { timeout: 10_000 })
  await page.locator('[data-inline-session-delete]').first().click()
  await page.waitForTimeout(2500)
  afterDelete = await page.locator('[data-inline-sessions]').first().locator('[data-inline-session]').count()
  const stillThere = await page.locator('[data-inline-sessions]').first().locator(`[data-inline-session="${victimId}"]`).count()
  check('行内「…」删除一个会话', afterDelete === allRows - 1 && stillThere === 0, {
    victim: victimId,
    before: allRows,
    after: afterDelete,
    stillThere,
  })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} inline-sessions head=${headRows} all=${allRows} after=${afterDelete}`,
  )
} catch (err) {
  check(`inline-sessions — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
