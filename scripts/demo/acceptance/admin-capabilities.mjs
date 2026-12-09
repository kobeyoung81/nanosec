// Step 2/3 of plans/channel-agent-batch2.md: the capability centre's three counts.
//
//   node scripts/demo/acceptance/admin-capabilities.mjs
//   DEMO_EMAIL=... DEMO_PASSWORD=... node ...
//
// It signs in to the admin console, opens /admin/capabilities and counts the DOM
// anchors the catalogue puts on each row. One line of output, exit 0 only when
// all three counts are the expected values.
//
// The credentials come from the environment or from tmp/pw/.env.demo (0600). They
// are never printed.
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')

function loadDemoEnv() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) return
  // From scripts/demo/acceptance up to the agent workspace, where tmp/pw lives.
  const candidates = [
    process.env.DEMO_ENV,
    process.env.HOME && path.resolve(process.env.HOME, 'tmp/pw/.env.demo'),
    path.resolve(here, '../../../../../tmp/pw/.env.demo'),
  ].filter(Boolean)
  for (const file of candidates) {
    if (!fs.existsSync(file)) continue
    for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
      const m = line.match(/^\s*([A-Z_]+)\s*=\s*(.*)\s*$/)
      if (!m) continue
      process.env[m[1]] ??= m[2]
    }
    return
  }
}

loadDemoEnv()
const EMAIL = process.env.DEMO_EMAIL
const PASSWORD = process.env.DEMO_PASSWORD
if (!EMAIL || !PASSWORD) {
  console.error('FAIL no demo credentials (DEMO_EMAIL / DEMO_PASSWORD, or tmp/pw/.env.demo)')
  process.exit(1)
}

const EXPECT = { permission: 24, tool: 6, mcpBus: 1 }

const browser = await chromium.launch({ args: ['--no-sandbox'] })
let failed = false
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
  await page.waitForTimeout(1500)

  await page.goto(`${BASE}/admin/capabilities`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[role="tab"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)

  const tab = (name) => page.getByRole('tab', { name })

  // A fixed wait is how a slow catalogue read became a 0: the tab is open but its
  // rows have not arrived. Wait for the rows (bounded), then count what is there —
  // a catalogue that is genuinely empty still counts 0 and still fails.
  const settle = async (selector, timeout = 20_000) => {
    const started = Date.now()
    while (Date.now() - started < timeout) {
      if ((await page.locator(selector).count()) > 0) break
      await page.waitForTimeout(300)
    }
    return page.locator(selector).count()
  }

  await tab('权限键').click()
  const permission = await settle('[data-permission-key]')

  await tab('内置工具').click()
  const tool = await settle('[data-tool-id]')
  const agentToolCount = await page.locator('[data-tool-id^="agent_"]').count()
  const agentToolIds = await page.locator('[data-tool-id^="agent_"]').evaluateAll((rows) =>
    rows.map((r) => r.getAttribute('data-tool-id')),
  )

  await tab('MCP 服务器').click()
  await settle('[data-mcp-id]')
  const mcpBus = await page.locator('[data-mcp-id="bus"]').count()
  const mcpIds = await page.locator('[data-mcp-id]').evaluateAll((rows) =>
    rows.map((r) => r.getAttribute('data-mcp-id')),
  )

  const ok = permission === EXPECT.permission && agentToolCount === EXPECT.tool && mcpBus === EXPECT.mcpBus
  failed = !ok
  console.log(`${ok ? 'ok  ' : 'FAIL'} count permission=${permission} tool=${agentToolCount} mcp_bus=${mcpBus}`)
  if (!ok) {
    console.log(`     expect permission=${EXPECT.permission} tool=${EXPECT.tool} mcp_bus=${EXPECT.mcpBus}`)
    console.log(`     agent tools: ${JSON.stringify(agentToolIds)}`)
    console.log(`     mcp ids:     ${JSON.stringify(mcpIds)}`)
  }
} catch (err) {
  failed = true
  console.log(`FAIL admin-capabilities — ${err.message.split('\n')[0]}`)
} finally {
  await browser.close()
}

process.exit(failed ? 1 : 0)
