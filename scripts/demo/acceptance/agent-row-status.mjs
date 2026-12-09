// The agent row after the 2026-12-08 change: a 32px avatar, the name on top and
// a small status line under it. Both widths are checked because the phone is
// where a row is easiest to squeeze.
//
//   node scripts/demo/acceptance/agent-row-status.mjs
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const SHOTS = path.resolve(here, '../../../../../tmp/pw/shots')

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
fs.mkdirSync(SHOTS, { recursive: true })

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  for (const profile of [
    { name: 'desktop', viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, isMobile: false, hasTouch: false },
    { name: 'mobile', viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true },
  ]) {
    const ctx = await browser.newContext({ ...profile, locale: 'zh-CN' })
    await ctx.addInitScript(() => {
      try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
    })
    const page = await ctx.newPage()
    await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
    await page.waitForSelector('input[type=email]', { timeout: 45_000 })
    await page.fill('input[type=email]', process.env.DEMO_EMAIL)
    await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
    await page.click('button[type=submit]')
    await page.waitForTimeout(2500)

    await page.goto(`${BASE}/agent?panel=agents`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
    await page.waitForSelector('[data-agent-row]', { timeout: 45_000 })
    await page.waitForTimeout(1500)

    const row = page.locator('[data-agent-row]').first()
    const avatar = await row.locator('[data-identity-avatar]').first().evaluate((el) => {
      const box = el.getBoundingClientRect()
      return { width: Math.round(box.width), height: Math.round(box.height) }
    })
    const status = await row.locator('[data-agent-status]').first().evaluate((el) => ({
      tone: el.getAttribute('data-agent-status'),
      text: (el.textContent || '').trim(),
      lineHeight: Math.round(el.getBoundingClientRect().height),
    }))

    check(`${profile.name}: 头像 32px`, avatar.width === 32 && avatar.height === 32, avatar)
    check(`${profile.name}: 名称下有状态行`, status.tone !== null && status.lineHeight > 0, status)

    // Force one running conversation for this agent: the line's text matters as
    // much as its presence, and a demo account can sit idle for days.
    const agentId = await row.getAttribute('data-agent-row')
    await page.route('**/api/user/v1/agents/attention*', (route) => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        conversations: [{
          agent_id: agentId, chat_id: 'probe-chat', session_id: 'probe-session',
          running: true, awaiting: false, updated_at: '2026-12-08T00:00:00Z',
        }],
      }),
    }))
    await page.waitForTimeout(12000)
    const running = page.locator(`[data-agent-row="${agentId}"] [data-agent-status="running"]`).first()
    const runningText = (await running.count()) > 0 ? (await running.textContent())?.trim() : ''
    check(`${profile.name}: 运行中时状态行有文字`, runningText === '进行中', { runningText })

    await page.screenshot({
      path: path.join(SHOTS, `agent-row-status-${profile.name}.png`),
      fullPage: false,
    })
    await ctx.close()
  }
} catch (err) {
  check(`agent-row-status — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
