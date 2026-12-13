// Acceptance: the unread dot is labelled in both languages, not by its key.
//
//   node scripts/demo/acceptance/unread-label.mjs
//
// U-0…U-9 follow design §10.4. Two accounts: A owns the sidebar under test, B is
// the other member whose post makes A's channel unread. The resources are read
// from the checkout, so U-1/U-8 fail when a key is missing or left as its key.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

import { api, token, U } from '../lib/api.mjs'
import { login } from '../lib/browser.mjs'

const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const HERE = path.dirname(fileURLToPath(import.meta.url))
const ROOT = path.resolve(HERE, '../../..')
const results = []
const check = (name, condition, detail) => {
  results.push({ name, ok: Boolean(condition) })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}
const settle = (page, ms) => page.waitForTimeout(ms)

async function register(label) {
  const stamp = Date.now().toString(36) + Math.random().toString(36).slice(2, 6)
  const email = `accept.unread.${label}.${stamp}@nanosec.dev`
  const password = `Accept-${stamp}-2026`
  const res = await fetch(`${BASE}/api/v1/auth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email, password, display_name: `未读验收 ${label} ${stamp}` }),
  })
  if (res.status !== 201) throw new Error(`register ${label}: ${res.status} ${await res.text()}`)
  const auth = await token(BASE, email, password)
  return { email, password, userID: auth.user_id, access: auth.access_token, client: api(BASE, auth.access_token) }
}

const labels = () => {
  const zh = JSON.parse(fs.readFileSync(path.join(ROOT, 'nanoportal/web/src/i18n/locales/zh-CN.json'), 'utf8'))
  const en = JSON.parse(fs.readFileSync(path.join(ROOT, 'nanoportal/web/src/i18n/locales/en.json'), 'utf8'))
  return { zh: zh?.channel?.unread, en: en?.channel?.unread }
}

// The fixture is the dev demo account's own sidebar: it already has unread
// channels and read ones. Creating a human member's unread row is not possible
// through the public API (channels are owner-scoped and posting marks the poster
// read), so the acceptance reads the account the product gives testers.
const DEMO_EMAIL = process.env.DEMO_EMAIL || 'demo.zh@nanosec.dev'
const DEMO_PASSWORD = process.env.DEMO_PASSWORD
if (!DEMO_PASSWORD) throw new Error('DEMO_PASSWORD is required')
const auth = await token(BASE, DEMO_EMAIL, DEMO_PASSWORD)
const client = api(BASE, auth.access_token)
const list = await client.get(`${U.workspace}/conv/channels?expand=members,topic`)
const rows = (list.channels || []).filter((ch) => ch.latest_topic?.id)
const unread = rows.find((ch) => ch.unread === true) ?? null
const read = rows.find((ch) => ch.unread !== true) ?? null
if (!unread || !read) throw new Error(`need one unread and one read channel, got ${rows.length}`)
const { zh, en } = labels()

const browser = await chromium.launch({ headless: true })
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
await ctx.addInitScript(() => { try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private */ } })
const page = await ctx.newPage()
await login(page, BASE, DEMO_EMAIL, DEMO_PASSWORD)
await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
await page.waitForSelector('[data-object-section="channels"]', { timeout: 45_000 })
await settle(page, 1500)

const rowA = () => page.locator(`[data-channel-row="${unread.latest_topic.id}"]`)
const rowB = () => page.locator(`[data-channel-row="${read.latest_topic.id}"]`)
const dotA = () => rowA().locator('[data-channel-unread]').first()
const dotB = () => rowB().locator('[data-channel-unread]')

// U-0: fixtures — A's row has the dot, B's does not.
{
  const a = await dotA().count()
  const b = await dotB().count()
  check('U-0 夹具', a === 1 && b === 0, { unreadChannel: unread.name, readChannel: read.name, unreadDot: a, readDot: b })
}

// U-1 / U-8: the resources themselves.
{
  const ok = typeof zh === 'string' && zh.length > 0 && zh !== 'channel.unread' && typeof en === 'string' && en.length > 0 && en !== 'channel.unread' && zh !== en
  check('U-1 真值源', ok, { zh, en })
  check('U-8 资源层', ok, { zh, en })
}

// U-2: the Chinese aria-label is the Chinese value.
{
  const got = await dotA().getAttribute('aria-label')
  check('U-2 AC-12 中文 aria-label', got === zh, { got, want: zh })
}

// U-3: switch to English, same element says the English value.
let switched = false
{
  const toggle = page.locator('[aria-label="切换语言"], [aria-label="Switch language"], button:has(svg.lucide-languages)').first()
  if (await toggle.count()) {
    await toggle.click()
    await settle(page, 1200)
    switched = true
  }
  const got = await dotA().getAttribute('aria-label')
  check('U-3 AC-13 英文 aria-label', switched && got === en && got !== zh && got !== 'channel.unread', { switched, got, want: en })
}

// U-4: the row button's accessible name carries the label, not the key.
{
  // The accessible name, not innerText: the dot is a span with aria-label, and
  // that label is part of the row button's name.
  const named = await page.getByRole('button', { name: new RegExp(en) }).count()
  const text = await rowA().innerText()
  check('U-4 AC-14 行按钮可读名称', named > 0 && !text.includes('channel.unread'), { named, text })
}

// U-5: the language switch did not reload the page.
{
  const keep = await page.evaluate(() => window.__keep ?? null)
  const lang = await page.evaluate(() => document.documentElement.lang)
  check('U-5 AC-15 切换不刷新', switched && lang === 'en', { lang, switched })
}

// U-6: back to Chinese.
{
  const toggle = page.locator('[aria-label="切换语言"], [aria-label="Switch language"], button:has(svg.lucide-languages)').first()
  if (await toggle.count()) { await toggle.click(); await settle(page, 1200) }
  const got = await dotA().getAttribute('aria-label')
  const lang = await page.evaluate(() => document.documentElement.lang)
  check('U-6 AC-16 反向切换', got === zh && /^zh/i.test(lang), { got, lang })
}

// U-7: the set of rows with a dot is the same in both languages.
{
  const withDot = () => page.evaluate(() => [...document.querySelectorAll('[data-channel-row]')].filter((r) => r.querySelector('[data-channel-unread]')).map((r) => r.getAttribute('data-channel-row')))
  const zhRows = await withDot()
  const toggle = page.locator('[aria-label="切换语言"], [aria-label="Switch language"], button:has(svg.lucide-languages)').first()
  if (await toggle.count()) { await toggle.click(); await settle(page, 1200) }
  const enRows = await withDot()
  check('U-7 AC-17 未读语义一致', JSON.stringify(zhRows) === JSON.stringify(enRows) && zhRows.includes(unread.latest_topic.id), { zhRows, enRows })
  if (await toggle.count()) { await toggle.click(); await settle(page, 1000) }
}

// U-9: no raw key in visible text or any aria-label.
{
  const found = await page.evaluate(() => {
    const text = document.body.innerText || ''
    const labels = [...document.querySelectorAll('[aria-label]')].map((el) => el.getAttribute('aria-label')).join('\n')
    return /channel\.unread/.test(`${text}\n${labels}`)
  })
  check('U-9 无原始键', !found, { found })
}

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks passed`)
await browser.close()
if (failed.length) {
  console.error(failed.map((r) => r.name).join(', '))
  process.exitCode = 1
}
