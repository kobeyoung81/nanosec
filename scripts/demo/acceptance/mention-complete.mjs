// Step 11 of plans/channel-agent-batch2.md: @ completes the channel's agents.
//
//   node scripts/demo/acceptance/mention-complete.mjs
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
const threads = await fetch(`${BASE}/api/user/v1/threads`, {
  headers: { authorization: `Bearer ${token}` },
}).then((r) => r.json())
const list = Array.isArray(threads) ? threads : (threads.threads ?? [])
const thread = list.find((t) => (t.members ?? []).some((m) => m.kind === 'agent'))
if (!thread) {
  console.log('FAIL no channel with agent members')
  process.exit(1)
}
const agentMembers = thread.members.filter((m) => m.kind === 'agent').length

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
  await page.waitForTimeout(2000)

  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(thread.id)}`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-composer-input]', { timeout: 45_000 })

  const box = page.locator('[data-composer-input]')
  await box.click()
  await page.keyboard.type('@')
  await page.waitForTimeout(500)

  const menu = await page.locator('[data-mention-menu]').count()
  const options = await page.locator('[data-mention-option]').count()
  check('输入 @ 弹出候选', menu === 1 && options > 0, { menu, options, agentMembers })
  check('候选数 = agent 成员数（≤6）', options === Math.min(agentMembers, 6), { options, agentMembers })

  const labels = await page.locator('[data-mention-option]').evaluateAll((els) => els.map((el) => el.textContent?.trim() ?? ''))
  const second = labels[1] ?? labels[0]
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await page.waitForTimeout(400)

  const value = await box.inputValue()
  const menuAfter = await page.locator('[data-mention-menu]').count()
  check('↓ + Enter 插入名字', value.includes(`@${second}`), { value, second })
  check('插入后菜单关闭', menuAfter === 0, { menuAfter })

  // Esc closes without inserting.
  await box.fill('')
  await page.keyboard.type('@')
  await page.waitForTimeout(300)
  await page.keyboard.press('Escape')
  await page.waitForTimeout(200)
  check('Esc 关闭且不插入', (await page.locator('[data-mention-menu]').count()) === 0, {
    value: await box.inputValue(),
  })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} mention-complete options=${options} inserted=${JSON.stringify(second)}`,
  )
} catch (err) {
  check(`mention-complete — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
