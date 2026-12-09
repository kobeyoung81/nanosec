// The phone after the 对话 / 群聊 split: both faces are panels of their own, so
// the default strip carries both; the roster is a drawer under the group header,
// and that drawer must not eat the screen.
//
//   node scripts/demo/acceptance/mobile-channel-tabs.mjs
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
const thread = list[0]
if (!thread) {
  console.log('FAIL no channel on the demo account')
  process.exit(1)
}

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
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
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('input[type=email]', { timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForTimeout(2500)

  const tabsOf = async () =>
    page
      .locator('[data-dock="center"] [data-tab-index]')
      .evaluateAll((els) => els.map((el) => el.textContent?.trim() ?? ''))

  // A group chat: the strip carries 对话 and 群聊 as two panels, no roster tab.
  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(thread.id)}`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-dock="center"] [data-tab-index]', { timeout: 45_000 })
  await page.waitForTimeout(2000)
  const channelTabs = await tabsOf()
  check('手机 tab 里同时有对话与群聊', /对话/.test(channelTabs.join(' ')) && /群聊/.test(channelTabs.join(' ')), { channelTabs })
  check('群聊没有「成员」tab', !channelTabs.some((tab) => /成员|Members/.test(tab)), { channelTabs })

  // The deep link lands on the group panel, and that panel is the visible one.
  const onChannel = await page.evaluate(() => {
    const visible = (id) => {
      const el = document.querySelector(`[data-plugin-id="${id}"]`)
      if (!el) return false
      const box = el.getBoundingClientRect()
      return box.width > 0 && box.height > 0 && el.offsetParent !== null
    }
    return { channel: visible('channel'), chat: visible('chat'), pane: Boolean(document.querySelector('[data-channel]')) }
  })
  check('?thread= 打开的是群聊面板', onChannel.channel && onChannel.pane, onChannel)

  // The roster is a drawer now: open it from the header and measure it against
  // the phone's viewport. A roster that pushes the transcript off the screen is
  // the failure this cap exists to prevent.
  await page.getByRole('button', { name: /打开成员列表|Open the member list/ }).first().click()
  await page.waitForSelector('[data-channel-members-panel]', { timeout: 20_000 })
  await page.waitForTimeout(600)
  const drawer = await page.locator('[data-channel-members-panel]').evaluate((el) => {
    const box = el.getBoundingClientRect()
    return {
      height: Math.round(box.height),
      viewport: window.innerHeight,
      rows: el.querySelectorAll('[data-member-row]').length,
      left: Math.round(box.left),
      right: Math.round(box.right),
      width: window.innerWidth,
    }
  })
  check('成员抽屉高度 ≤ 视口 60%', drawer.height <= drawer.viewport * 0.6, drawer)
  check('成员抽屉在屏幕内', drawer.left >= 0 && drawer.right <= drawer.width, drawer)
  check('成员抽屉里有成员行', drawer.rows > 0, drawer)

  // A chat: its own set, and it must not carry a roster tab either.
  await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-dock="center"] [data-tab-index]', { timeout: 45_000 })
  await page.waitForTimeout(2000)
  const chatTabs = await tabsOf()
  // The condition names the channel only. The chat's set is printed for the
  // record, not judged: a cold module graph can still be settling when the page
  // paints, and a shrunken observed set is not a product decision.
  check('单聊没有「成员」tab', !chatTabs.some((tab) => /成员|Members/.test(tab)), { chatTabs })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} mobile-channel-tabs tabs=${channelTabs.length} drawer=${drawer.height}/${drawer.viewport} chat=${chatTabs.length}`,
  )
} catch (err) {
  check(`mobile-channel-tabs — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
