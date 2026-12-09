// Acceptance (1) of plans/channel-agent-batch2.md: a brand-new account sees its
// built-in agent without any seeding call.
//
//   node scripts/demo/acceptance/new-account.mjs
//
// Registers a free account (dev needs no invitation), signs in through the page,
// and waits for the sidebar to render a row whose name contains NanoSec. The
// script never calls me/agents itself: the row has to come from the page.
import { chromium } from 'playwright'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const stamp = Date.now().toString(36)
const EMAIL = `accept.genesis.${stamp}@nanosec.dev`
const PASSWORD = `Accept-${stamp}-2026`

const results = []
const check = (name, condition, detail) => {
  results.push({ name, ok: Boolean(condition) })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}

const registered = await fetch(`${BASE}/api/v1/auth/register`, {
  method: 'POST',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ email: EMAIL, password: PASSWORD, display_name: `验收 ${stamp}` }),
})
check('注册 201', registered.status === 201, { status: registered.status })

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('input[type=email]', { timeout: 45_000 })
  await page.fill('input[type=email]', EMAIL)
  await page.fill('input[type=password]', PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForURL(/\/agent/, { timeout: 60_000 })

  // The row is the page's own doing: no seeding request in this process.
  await page.waitForSelector('[data-object-kind="agent"]', { timeout: 30_000 })
  const rows = await page.locator('[data-object-kind="agent"]').evaluateAll((els) =>
    els.map((el) => el.textContent?.trim() ?? ''))
  const genesis = rows.find((text) => /NanoSec/.test(text))
  check('侧栏出现 NanoSec', Boolean(genesis), { rows })
  check('只有一个内置智能体', rows.filter((t) => /NanoSec/.test(t)).length === 1, { rows: rows.length })

  console.log(`${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} new-account genesis-visible rows=${rows.length}`)
} catch (err) {
  check(`new-account — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
