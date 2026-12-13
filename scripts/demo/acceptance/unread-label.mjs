// Acceptance: the unread dot is labelled in both languages, not by its key.
//
//   node scripts/demo/acceptance/unread-label.mjs
//   node scripts/demo/acceptance/unread-label.mjs --labels-only
//   DEMO_EMAIL=... DEMO_PASSWORD=... node scripts/demo/acceptance/unread-label.mjs
//
// U-0…U-9 follow design §10.4. The account under test signs in to the real dev
// portal; its own agent is the other author, because a channel's only human
// member is its owner (nanoworkspace/internal/server/conv.go:181-190) and the
// dot needs a message from somebody else (store/conv_reads.go:67-71). The
// resources are read from the checkout, so U-1/U-8 fail when a key is missing,
// still the key name, or the same in both languages — that is AC-20's hook.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

import { api, token, U } from '../lib/api.mjs'
import { login } from '../lib/browser.mjs'

const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const HERE = path.dirname(fileURLToPath(import.meta.url))
const ROOT = path.resolve(HERE, '../../..')
const OUT = process.env.OUT_DIR || path.resolve(HERE, '../../../../../uat/dock-e2e/logs')
fs.mkdirSync(OUT, { recursive: true })

function loadDemoEnv() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) return
  for (const file of [
    process.env.DEMO_ENV,
    path.resolve(HERE, '../../../../../tmp/pw/.env.demo'),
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
  results.push({ name, ok: Boolean(condition), detail })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}
const settle = (page, ms) => page.waitForTimeout(ms)
const escapeRe = (s) => String(s).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

const labels = () => {
  const zh = JSON.parse(fs.readFileSync(path.join(ROOT, 'nanoportal/web/src/i18n/locales/zh-CN.json'), 'utf8'))
  const en = JSON.parse(fs.readFileSync(path.join(ROOT, 'nanoportal/web/src/i18n/locales/en.json'), 'utf8'))
  return { zh: zh?.channel?.unread, en: en?.channel?.unread, zhFlat: Object.hasOwn(zh, 'channel.unread'), enFlat: Object.hasOwn(en, 'channel.unread') }
}

const { zh, en, zhFlat, enFlat } = labels()
const resourcesOK = typeof zh === 'string' && zh.length > 0 && zh !== 'channel.unread' && !zhFlat
  && typeof en === 'string' && en.length > 0 && en !== 'channel.unread' && !enFlat && zh !== en

// The resource half runs on its own: AC-20's three injections only move these
// files, and the point is that the same assertions go red.
{
  check('U-1 真值源', resourcesOK, { zh, en, zhFlat, enFlat })
  check('U-8 资源层', resourcesOK, { zh, en })
}
if (process.argv.includes('--labels-only')) {
  const failed = results.filter((r) => !r.ok)
  console.log(`\n${results.length - failed.length}/${results.length} checks passed`)
  fs.writeFileSync(path.join(OUT, 'unread-label-resources.json'), JSON.stringify({ at: new Date().toISOString(), zh, en, zhFlat, enFlat, results }, null, 2))
  if (failed.length) process.exitCode = 1
  process.exit()
}

async function account() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) {
    const auth = await token(BASE, process.env.DEMO_EMAIL, process.env.DEMO_PASSWORD)
    return { email: process.env.DEMO_EMAIL, password: process.env.DEMO_PASSWORD, auth }
  }
  const stamp = Date.now().toString(36) + Math.random().toString(36).slice(2, 6)
  const email = `accept.unread.${stamp}@nanosec.dev`
  const password = `Accept-${stamp}-2026`
  const res = await fetch(`${BASE}/api/v1/auth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email, password, display_name: `未读验收 ${stamp}` }),
  })
  if (res.status !== 201) throw new Error(`register: ${res.status} ${await res.text()}`)
  const auth = await token(BASE, email, password)
  return { email, password, auth }
}

const acc = await account()
const client = api(BASE, acc.auth.access_token)
const agents = await client.get(`${U.user}/me/agents`)
const agentID = (agents.find((a) => a.status === 'running') || agents[0])?.id
if (!agentID) throw new Error('no agent to answer as the other author')

// One channel with a message from the account's own agent (unread), one with
// only the account's own post (read).
async function makeChannel(name, { withAgent }) {
  const made = await client.post(`${U.workspace}/conv/channels`, {
    kind: 'group',
    name,
    member_ids: withAgent ? [agentID] : [],
  })
  const id = made.channel.id
  const thread = await client.post(`${U.workspace}/conv/channels/${encodeURIComponent(id)}/threads`, { title: name })
  return { id, topicID: thread.thread.id, name }
}

const stamp = Date.now().toString(36)
const unread = await makeChannel(`验收·未读 ${stamp}`, { withAgent: true })
const read = await makeChannel(`验收·已读 ${stamp}`, { withAgent: false })
await client.post(`${U.workspace}/conv/threads/${encodeURIComponent(unread.topicID)}/messages`, { content: '请回复 ok（未读验收）' })
await client.post(`${U.workspace}/conv/threads/${encodeURIComponent(read.topicID)}/messages`, { content: '已读频道内容' })

// The agent answers in its own time; the channel row turns unread when its reply
// lands (next_seq > last_read_seq).
let unreadSeen = false
for (let i = 0; i < 30 && !unreadSeen; i += 1) {
  await new Promise((r) => setTimeout(r, 2000))
  const list = await client.get(`${U.workspace}/conv/channels?expand=members,topic`)
  const row = (list.channels || []).find((c) => c.id === unread.id)
  unreadSeen = Boolean(row?.unread)
  if (i === 29) console.log(`info fixture unread=${row?.unread} next=${row?.latest_topic?.next_seq}`)
}

const browser = await chromium.launch({ headless: true })
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
await ctx.addInitScript(() => { try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private */ } })
const page = await ctx.newPage()
const pageErrors = []
page.on('pageerror', (err) => pageErrors.push(String(err)))
await login(page, BASE, acc.email, acc.password)
await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
await page.waitForSelector('[data-object-section="channels"], [data-channel-row]', { timeout: 45_000 })
await settle(page, 1800)
await page.screenshot({ path: path.join(OUT, 'unread-zh.png') })

const rowA = () => page.locator(`[data-channel-row="${unread.topicID}"]`)
const rowB = () => page.locator(`[data-channel-row="${read.topicID}"]`)
const dotA = () => rowA().locator('[data-channel-unread]').first()
const dotB = () => rowB().locator('[data-channel-unread]')
const toggle = () => page.locator('[aria-label="切换语言"], [aria-label="Switch language"], button:has(svg.lucide-languages)').first()

// U-0: fixtures — A's row has the dot, B's does not.
{
  const a = await dotA().count()
  const b = await dotB().count()
  check('U-0 夹具', unreadSeen && a === 1 && b === 0, { unreadSeen, unreadDot: a, readDot: b, topic: unread.topicID })
}

// U-2: the Chinese aria-label is the Chinese value.
{
  const got = await dotA().getAttribute('aria-label')
  check('U-2 AC-12 中文 aria-label', got === zh && got !== 'channel.unread', { got, want: zh })
}

// U-4: the row button's accessible name carries that value (Chinese UI).
{
  const named = await rowA().getByRole('button', { name: new RegExp(escapeRe(zh)) }).count()
  const text = await rowA().innerText()
  check('U-4 AC-14 行按钮可读名称', named >= 1 && !text.includes('channel.unread'), { named, text })
}

// U-3 / U-5: English says the English value, without a full page reload.
let zhRows = []
{
  zhRows = await page.evaluate(() => [...document.querySelectorAll('[data-channel-row]')]
    .filter((r) => r.querySelector('[data-channel-unread]')).map((r) => r.getAttribute('data-channel-row')).sort())
  await page.evaluate(() => { window.__keep = 1 })
  await toggle().click()
  await settle(page, 1500)
  const got = await dotA().getAttribute('aria-label')
  const keep = await page.evaluate(() => window.__keep ?? null)
  const lang = await page.evaluate(() => document.documentElement.lang)
  await page.screenshot({ path: path.join(OUT, 'unread-en.png') })
  check('U-3 AC-13 英文 aria-label', got === en && got !== zh && got !== 'channel.unread', { got, want: en })
  check('U-5 AC-15 切换不刷新', keep === 1 && lang === 'en', { keep, lang })
}

// U-7: the same rows carry the dot in both languages.
{
  const enRows = await page.evaluate(() => [...document.querySelectorAll('[data-channel-row]')]
    .filter((r) => r.querySelector('[data-channel-unread]')).map((r) => r.getAttribute('data-channel-row')).sort())
  check('U-7 AC-17 未读语义一致', JSON.stringify(zhRows) === JSON.stringify(enRows) && zhRows.includes(unread.topicID) && !zhRows.includes(read.topicID), { zhRows, enRows })
}

// U-6: back to Chinese.
{
  await toggle().click()
  await settle(page, 1500)
  const got = await dotA().getAttribute('aria-label')
  const lang = await page.evaluate(() => document.documentElement.lang)
  check('U-6 AC-16 反向切换', got === zh && /^zh/i.test(lang), { got, lang })
}

// U-9: no raw key in visible text or any aria-label.
{
  const found = await page.evaluate(() => {
    const text = document.body.innerText || ''
    const attrs = [...document.querySelectorAll('[aria-label]')].map((el) => el.getAttribute('aria-label')).join('\n')
    return /channel\.unread/.test(`${text}\n${attrs}`)
  })
  check('U-9 无原始键', !found, { found })
}

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks passed`)
fs.writeFileSync(path.join(OUT, 'unread-label.json'), JSON.stringify({
  base: BASE, at: new Date().toISOString(), account: acc.email, zh, en,
  fixture: { unread: unread.id, unreadTopic: unread.topicID, read: read.id, readTopic: read.topicID },
  results, pageErrors,
}, null, 2))
await browser.close()
if (failed.length || pageErrors.length) {
  console.error(`${failed.map((r) => r.name).join(', ')}${pageErrors.length ? ` | pageErrors: ${pageErrors.join(' | ')}` : ''}`)
  process.exitCode = 1
}
