// Acceptance (5) of plans/channel-agent-batch2.md: one sidebar list holds both
// kinds, and both kinds can be pinned.
//
//   node scripts/demo/acceptance/sidebar-objects.mjs
//
// Pins one agent and one channel, then reads the DOM: two rows in the pinned
// section, and neither id left behind in its own section. The account's pins are
// restored afterwards, even when a check fails.
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')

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

const token = await login()
const authHeaders = { authorization: `Bearer ${token}`, 'content-type': 'application/json' }
const original = await fetch(`${BASE}/api/user/v1/agent-pins`, { headers: authHeaders })
  .then((r) => r.json())
  .then((b) => b.items ?? [])

// The check is "clicking pin pins". It must start from a known empty list, or a
// pin left behind by an earlier run turns the same click into an unpin.
await fetch(`${BASE}/api/user/v1/agent-pins`, {
  method: 'PUT',
  headers: authHeaders,
  body: JSON.stringify({ items: [] }),
})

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
  await page.waitForSelector('[data-agent-row]', { timeout: 45_000 })
  await page.waitForTimeout(1500)

  const kinds = async () => ({
    agent: await page.locator('[data-object-kind="agent"]').count(),
    channel: await page.locator('[data-object-kind="channel"]').count(),
  })
  const initial = await kinds()
  check('两类行同屏：agent > 0', initial.agent > 0, initial)
  check('两类行同屏：channel > 0', initial.channel > 0, initial)

  const agentRow = page.locator('[data-object-kind="agent"]').first()
  const channelRow = page.locator('[data-object-kind="channel"]').first()
  const agentID = await agentRow.getAttribute('data-agent-row')
  const channelID = await channelRow.getAttribute('data-channel-row')

  // A channel pins from its own row button.
  await channelRow.getByRole('button', { name: /置顶|Pin/ }).first().click()
  await page.waitForTimeout(1200)

  // An agent pins from its actions menu.
  await agentRow.getByRole('button', { name: /操作|Actions/ }).first().click()
  await page.getByRole('menuitem', { name: /^置顶$|^Pin$/ }).first().click()
  await page.waitForTimeout(1200)

  const pinned = await page.locator('[data-pinned] [data-object]').count()
  check('置顶段 2 行', pinned === 2, { pinned })

  const pinnedIDs = await page
    .locator('[data-pinned] [data-object]')
    .evaluateAll((rows) => rows.map((r) => r.getAttribute('data-agent-row') || r.getAttribute('data-channel-row')))
  check('置顶的正是这两类各一个', pinnedIDs.includes(agentID) && pinnedIDs.includes(channelID), { pinnedIDs, agentID, channelID })

  const dupAgent = await page.locator(`[data-object-section="pinned"] ~ * [data-agent-row="${agentID}"]`).count()
  const dupChannel = await page.locator(`[data-object-section="pinned"] ~ * [data-channel-row="${channelID}"]`).count()
  const inPinned = await page
    .locator(`[data-pinned] [data-agent-row="${agentID}"], [data-pinned] [data-channel-row="${channelID}"]`)
    .count()
  check('工作项段不重复', dupAgent === 0 && dupChannel === 0, { dupAgent, dupChannel, inPinned })

  const counts = await page
    .locator('[data-pinned] [data-object] [data-object-count]')
    .evaluateAll((rows) => rows.map((r) => r.textContent?.trim()))
  check('置顶行带计数槽', counts.length === 2 && counts.every((c) => c && /\d/.test(c)), { counts })

  // The retired panel used to be the only way to create a channel. The section
  // header's button has to open the form, or the feature is gone with the panel.
  const createButton = page.locator('[data-object-section="channels"] button[aria-label="新建频道"]')
  const hasCreate = await createButton.count()
  if (hasCreate > 0) {
    await createButton.first().click()
    await page.waitForTimeout(500)
  }
  const form = await page.locator('[data-channel-create]').count()
  check('侧栏能打开新建频道表单', hasCreate === 1 && form === 1, { hasCreate, form })
  if (form > 0) {
    await page.keyboard.press('Escape')
    await page.waitForTimeout(200)
  }

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} sidebar-objects kinds agent=${initial.agent} channel=${initial.channel} pinned=${pinned} dup=${dupAgent + dupChannel}`,
  )
} catch (err) {
  check(`sidebar-objects — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
  // Put the account back the way it was, whatever happened above.
  await fetch(`${BASE}/api/user/v1/agent-pins`, {
    method: 'PUT',
    headers: authHeaders,
    body: JSON.stringify({ items: original }),
  }).catch(() => {})
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
