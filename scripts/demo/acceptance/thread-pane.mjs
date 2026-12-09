// Acceptance (3) of plans/channel-agent-batch2.md: a channel is the chat's own
// pane, not a second renderer.
//
//   node scripts/demo/acceptance/thread-pane.mjs
//
// Opens the first channel of the demo account through ?thread=<id> and counts the
// DOM the chat already uses: one transcript, one composer, one channel header,
// and the header's member count equal to the thread's.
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
// The channel panel reads the conversation domain now (workspace_conv_*): a
// channel is one row and its newest topic is what the pane opens.
const channels = await fetch(`${BASE}/api/v1/workspace/conv/channels?expand=members,topic`, {
  headers: { authorization: `Bearer ${token}` },
}).then((r) => r.json())
// An agent-to-agent direct message is read-only and has no composer, so this
// acceptance needs a group channel with an agent in it; the roster comes inline.
const rows = channels.channels ?? []
const channel =
  rows.find((row) => row.kind !== 'private' && (row.members ?? []).some((m) => m.member_kind === 'agent')) ??
  rows.find((row) => row.kind !== 'private') ??
  rows[0]
if (!channel) {
  console.log('FAIL no channel on the demo account')
  process.exit(1)
}
const detail = await fetch(`${BASE}/api/v1/workspace/conv/channels/${encodeURIComponent(channel.id)}`, {
  headers: { authorization: `Bearer ${token}` },
}).then((r) => r.json())
const topic = (detail.threads ?? [])[0]
if (!topic) {
  console.log('FAIL the channel has no topic')
  process.exit(1)
}
const thread = { id: topic.id, title: channel.name ?? topic.title }
const memberCount = (detail.members ?? []).length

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
  await page.waitForSelector('[data-channel-header]', { timeout: 45_000 })
  await page.waitForTimeout(1500)

  // Counted the way a reader sees them: an open channel covers the chat panes
  // instead of unmounting them, so their transcripts and composers are still in
  // the DOM — hidden.
  const visibleCount = (selector) =>
    page.locator(selector).evaluateAll((els) =>
      els.filter((el) => el.offsetParent !== null && getComputedStyle(el).visibility !== 'hidden').length)
  const transcript = await visibleCount('[data-transcript]')
  const composer = await visibleCount('[data-composer-input]')
  const header = await page.locator('[data-channel-header]').count()
  const countText = (await page.locator('[data-channel-header] [data-member-count]').textContent())?.trim() ?? ''
  const parsed = Number((countText.match(/\d+/) ?? [])[0])
  check('[data-transcript] = 1', transcript === 1, { transcript })
  check('[data-composer-input] = 1', composer === 1, { composer })
  check('[data-channel-header] = 1', header === 1, { header })
  check('群头人数 = 成员数', parsed === memberCount, { parsed, memberCount, countText })

  // The author line only exists once there is a message: post one through the
  // channel's own composer, then read the rendered row back. This is also the
  // proof that the composer is wired to the ledger rather than drawn.
  const stamp = new Date().toISOString().slice(11, 19)
  await page.fill('[data-composer-input]:visible', `验收：作者行 ${stamp}`)
  await page.keyboard.press('Enter')
  await page.waitForTimeout(4000)
  const authorRows = await page.locator('[data-author], [data-speaker]').count()
  const transcriptRows = await page.locator('[data-message-row]').count()
  check('消息带作者行', authorRows > 0, { authorRows, transcriptRows })

  // The group chat is a plugin of its own now: it lives beside the conversation
  // in the same dock, not as an overlay drawn over it.
  const panels = await page.evaluate(() => {
    const want = (id) => {
      const el = document.querySelector(`[data-plugin-id="${id}"]`)
      if (!el) return null
      const box = el.getBoundingClientRect()
      return { present: true, width: Math.round(box.width) }
    }
    return {
      chat: want('chat'),
      channel: want('channel'),
      overlay: document.querySelectorAll('[data-channel-pane]').length,
      centerTabs: [...document.querySelectorAll('[data-dock="center"] [data-tab-index]')].map((el) => el.textContent?.trim() ?? ''),
    }
  })
  check('对话与群聊是两个独立面板', Boolean(panels.chat?.present) && Boolean(panels.channel?.present), panels)
  check('群聊不再覆盖对话（无覆盖层）', panels.overlay === 0, { overlay: panels.overlay })
  check('中间 dock 同时有「对话」「频道」两个标签', /对话/.test(panels.centerTabs.join(' ')) && /频道|群聊/.test(panels.centerTabs.join(' ')), { centerTabs: panels.centerTabs })
  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} thread-pane transcript=${transcript} composer=${composer} header=${header} members=${parsed}`,
  )
} catch (err) {
  check(`thread-pane — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
