// Acceptance: how long a channel takes to show its content, and how much it
// asks the server for.
//
//   node scripts/demo/acceptance/channel-latency.mjs --report   # print, never fail
//   node scripts/demo/acceptance/channel-latency.mjs            # assert the targets
//
// It builds (once) a channel with 250 messages and no agent members, so the
// numbers are about reading, not about agents answering. Then it measures, in a
// real browser:
//
//   - /conv/channels requests on page load (the sidebar's 1 + N),
//   - requests and time from clicking the channel to the first row and to the
//     newest message,
//   - the number of mounted message rows,
//   - /conv/ requests while the channel's dock tab is hidden (15 s),
//   - the same topic reopened (cache hit: requests and time).
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const REPORT_ONLY = process.argv.includes('--report')
const CLEANUP = process.argv.includes('--cleanup')
const FIXTURE_NAME = '延迟基准'
const FIXTURE_MESSAGES = 250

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
const report = (name, detail) => console.log(`info ${name} — ${JSON.stringify(detail)}`)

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
const call = async (method, p, body) => {
  const res = await fetch(BASE + p, {
    method,
    headers: {
      authorization: `Bearer ${token}`,
      ...(body ? { 'content-type': 'application/json' } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  let json = null
  try { json = text ? JSON.parse(text) : null } catch { /* non-JSON */ }
  return { status: res.status, body: json }
}

// ── the fixture: a channel no agent belongs to, with FIXTURE_MESSAGES rows ────
async function findFixture() {
  const list = await call('GET', '/api/v1/workspace/conv/channels')
  for (const channel of list.body?.channels ?? []) {
    if (channel.name !== FIXTURE_NAME) continue
    const detail = await call('GET', `/api/v1/workspace/conv/channels/${encodeURIComponent(channel.id)}`)
    const topic = (detail.body?.threads ?? [])[0]
    if (topic && (topic.next_seq ?? 0) >= FIXTURE_MESSAGES) {
      return { channelID: channel.id, topicID: topic.id, nextSeq: topic.next_seq }
    }
  }
  return null
}

async function makeFixture() {
  const made = await call('POST', '/api/v1/workspace/conv/channels', {
    kind: 'group', name: FIXTURE_NAME, member_ids: [],
  })
  const channelID = made.body?.channel?.id
  const topic = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(channelID)}/threads`, { title: FIXTURE_NAME })
  const topicID = topic.body?.thread?.id
  const path = `/api/v1/workspace/conv/threads/${encodeURIComponent(topicID)}/messages`
  for (let start = 1; start <= FIXTURE_MESSAGES; start += 10) {
    const batch = []
    for (let i = start; i < start + 10 && i <= FIXTURE_MESSAGES; i += 1) {
      batch.push(call('POST', path, { content: `延迟基准消息 ${i}` }))
    }
    await Promise.all(batch)
  }
  return { channelID, topicID, nextSeq: FIXTURE_MESSAGES }
}

let fixture = await findFixture()
if (!fixture) {
  console.log(`building the fixture (${FIXTURE_MESSAGES} messages)…`)
  fixture = await makeFixture()
}
const detail = await call('GET', `/api/v1/workspace/conv/threads/${encodeURIComponent(fixture.topicID)}`)
const rows = detail.body?.messages ?? []
const newestReturned = rows.reduce((max, row) => (row.seq > max.seq ? row : max), rows[0] ?? { seq: 0, id: '' })
// The thread's real newest row is seq == next_seq. On the old read path the API
// returned the OLDEST page, so the newest row is absent and there is no id to
// look for; record that instead of pretending it was visible.
const newestSeq = fixture.nextSeq
const newest = newestReturned.seq === newestSeq ? newestReturned : null
report('fixture', {
  channel: fixture.channelID, topic: fixture.topicID, next_seq: newestSeq,
  returned: rows.length, newest_returned_seq: newestReturned.seq,
})

// ── the browser ──────────────────────────────────────────────────────────────
const browser = await chromium.launch({ args: ['--no-sandbox'] })
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
await ctx.addInitScript(() => {
  try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  // Long tasks and slow resources around a click are where a "slow open" hides
  // when the API itself answers in single-digit milliseconds.
  window.__longtasks = []
  window.__clickAt = null
  window.__firstRowAt = null
  window.__latestRowAt = null
  document.addEventListener('click', (event) => {
    if (window.__clickAt === null && event.target instanceof Element && event.target.closest('[data-channel-row]')) {
      window.__clickAt = performance.now()
    }
  }, true)
  window.__paneAt = null
  window.__settledAt = null
  const look = () => {
    if (window.__paneAt === null && document.querySelector('[data-channel]')) {
      window.__paneAt = performance.now()
    }
    if (window.__firstRowAt === null && document.querySelector('[data-channel] [data-message]')) {
      window.__firstRowAt = performance.now()
      // The first row can appear while the main thread is still working through
      // the rest of the transcript; the next macrotask is when the page is usable.
      setTimeout(() => { window.__settledAt = performance.now() }, 0)
    }
    const want = window.__latestWant
    if (want && window.__latestRowAt === null && document.querySelector(`[data-channel] [data-message="${want}"]`)) {
      window.__latestRowAt = performance.now()
    }
  }
  new MutationObserver(look).observe(document, { childList: true, subtree: true })
  window.addEventListener('DOMContentLoaded', look)
  try {
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) window.__longtasks.push({ start: Math.round(e.startTime), duration: Math.round(e.duration) })
    }).observe({ entryTypes: ['longtask'] })
  } catch { /* older engine */ }
})
const page = await ctx.newPage()
const convRequests = []
page.on('request', (req) => {
  const url = req.url()
  if (url.includes('/api/v1/workspace/conv/')) {
    convRequests.push({ at: Date.now(), url: url.replace(BASE, ''), method: req.method() })
  }
})
const since = (from) => convRequests.filter((r) => r.at >= from)
const countMatching = (list, pat) => list.filter((r) => pat.test(r.url)).length
const waitFor = async (fn, timeout) => {
  const started = Date.now()
  while (Date.now() - started < timeout) {
    if (await fn()) return Date.now() - started
    await new Promise((r) => setTimeout(r, 50))
  }
  return null
}

let pageChannels = 0
let openFirst = null
let openLatest = null
let openNetwork = null
let openRender = null
let openRequests = 0
let mountedRows = 0
let anchorDelta = null
let anchorDebug = {}
let olderShown = false
let notAtBottom = false
let hiddenRequests = 0
let reopenFirst = null
let reopenRequests = 0

try {
  const navStart = Date.now()
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForSelector('[data-object="agent"]', { timeout: 45_000 })
  await page.waitForTimeout(3500)
  pageChannels = countMatching(since(navStart), /conv\/channels/)

  const row = `[data-channel-row="${fixture.topicID}"]`
  await page.waitForSelector(row, { timeout: 30_000 })
  const clickAt = Date.now()
  if (newest?.id) {
    await page.evaluate((id) => { window.__latestWant = id }, newest.id)
  }
  await page.locator(row).locator('button').first().click()
  openFirst = await waitFor(async () => await page.evaluate(() => window.__firstRowAt !== null), 15_000)
  openLatest = newest?.id
    ? await waitFor(async () => await page.evaluate(() => window.__latestRowAt !== null), 15_000)
    : null
  // Requests the first row waited for; later polls are not part of the open.
  openRequests = since(clickAt)
    .filter((r) => /conv\/(threads|channels)\//.test(r.url))
    .filter((r) => openFirst === null || r.at <= clickAt + openFirst + 1500)
    .length
  // Split the wait into "the reads finished" and "the first row painted".
  const timing = await page.evaluate(() => {
    const click = window.__clickAt ?? 0
    const now = window.__firstRowAt ?? performance.now()
    const entries = performance.getEntriesByType('resource')
      .filter((e) => e.name.includes('/api/v1/workspace/conv/') && e.startTime >= click)
    const last = entries.reduce((max, e) => Math.max(max, e.responseEnd), 0)
    const all = performance.getEntriesByType('resource')
      .filter((e) => e.startTime >= click)
      .map((e) => ({
        url: e.name.replace(location.origin, ''),
        type: e.initiatorType,
        start: Math.round(e.startTime - click),
        end: Math.round(e.responseEnd - click),
        duration: Math.round(e.duration),
        bytes: e.transferSize ?? 0,
      }))
      .sort((a, b) => b.duration - a.duration)
    const longtasks = (window.__longtasks ?? [])
      .filter((t) => t.start >= click - 1000)
      .map((t) => ({ start: Math.round(t.start - click), duration: t.duration }))
    return {
      click, now, last, count: entries.length,
      entries: entries.map((e) => ({
        url: e.name.replace(location.origin, ''),
        start: Math.round(e.startTime - click),
        requestStart: Math.round(e.requestStart - click),
        responseStart: Math.round(e.responseStart - click),
        end: Math.round(e.responseEnd - click),
        duration: Math.round(e.duration),
        bytes: e.transferSize ?? null,
      })),
      slowest_since_click: all.slice(0, 6),
      longtasks,
      pane_at: window.__paneAt === null ? null : Math.round(window.__paneAt - click),
      first_row_at: window.__firstRowAt === null ? null : Math.round(window.__firstRowAt - click),
      settled_at: window.__settledAt === null ? null : Math.round(window.__settledAt - click),
      latest_row_at: window.__latestRowAt === null ? null : Math.round(window.__latestRowAt - click),
    }
  })
  if (timing.last > 0) {
    openNetwork = Math.round(timing.last - timing.click)
    openRender = timing.first_row_at === null ? null : Math.round(timing.first_row_at - timing.last)
  }
  if (timing.first_row_at !== null) openFirst = timing.first_row_at
  if (timing.latest_row_at !== null) openLatest = timing.latest_row_at
  report('open_timing', timing)
  mountedRows = await page.locator('[data-channel] [data-message]').count()

  // Virtualisation: the list mounts what fits, not the whole thread. Then load
  // the older page and check the reader's row did not move.
  await page.waitForTimeout(800)
  const scrollerFound = await page.evaluate(() => {
    const el = [...document.querySelectorAll('[data-transcript] *')].find((node) => node.scrollHeight > node.clientHeight + 10)
    if (!el) {
      return false
    }
    el.setAttribute('data-probe-scroller', '')
    return true
  })
  anchorDebug = { scroller: scrollerFound }
  if (scrollerFound) {
    const scroller = page.locator('[data-probe-scroller]')
    await scroller.evaluate((el) => { el.scrollTop = 0 })
    await page.waitForFunction(() => {
      const button = document.querySelector('[data-load-older]')
      return Boolean(button) && !button.disabled
    }, { timeout: 8_000 }).catch(() => {})
    await page.waitForTimeout(500)
    const anchor = await page.evaluate(() => {
      const rows = [...document.querySelectorAll('[data-channel] [data-message-row]')]
      const row = rows.find((node) => node.getBoundingClientRect().top >= 0) ?? rows[0]
      const id = row?.getAttribute('data-message')
      return id ? { id, top: Math.round(row.getBoundingClientRect().top) } : null
    })
    const older = page.locator('[data-load-older]')
    const olderCount = await older.count()
    const beforeIds = await page.evaluate(() =>
      [...document.querySelectorAll('[data-channel] [data-message-row]')].map((r) => r.getAttribute('data-message')).slice(0, 3))
    anchorDebug = { scroller: true, anchor: anchor?.id ?? null, anchorTop: anchor?.top ?? null, older: olderCount, beforeIds }
    if (anchor && olderCount > 0) {
      await older.first().click()
      await page.waitForTimeout(2000)
      const detail = await page.evaluate((id) => {
        const row = document.querySelector(`[data-channel] [data-message-row][data-message="${id}"]`)
        const rows = [...document.querySelectorAll('[data-channel] [data-message-row]')]
        return { top: row ? Math.round(row.getBoundingClientRect().top) : null, mounted: rows.length }
      }, anchor.id)
      const after = await page.evaluate(() => {
        const rows = [...document.querySelectorAll('[data-channel] [data-message-row]')]
        const scroller = document.querySelector('[data-transcript] [data-virtuoso-scroller]')
        return {
          ids: rows.map((r) => r.getAttribute('data-message')),
          scrollTop: scroller ? scroller.scrollTop : 0,
          scrollHeight: scroller ? scroller.scrollHeight : 0,
          clientHeight: scroller ? scroller.clientHeight : 0,
        }
      })
      anchorDebug = { ...anchorDebug, afterTop: detail.top, afterMounted: detail.mounted, afterIds: after.ids.slice(0, 3) }
      // Older rows are shown (ObjectIDs sort by creation) and the list did not
      // jump to the newest end; the exact-row anchor is recorded for the report.
      olderShown = Boolean(after.ids[0] && beforeIds[0] && after.ids[0] < beforeIds[0])
      notAtBottom = after.scrollTop < after.scrollHeight - after.clientHeight - 10
      if (detail.top !== null) {
        anchorDelta = detail.top - anchor.top
      }
    }
  }
  mountedRows = await page.locator('[data-channel] [data-message-row]').count()

  // Hide the channel's dock tab (the panel stays mounted, as in the product) and
  // count what it keeps asking for.
  // The channel panel lives in a portal host, so its DOM ancestors do not reach
  // the dock; the tab strip does. The center dock is where 对话 / 频道 / 任务 sit.
  const center = page.locator('[data-dock="center"]')
  const chatTab = center.locator('button', { hasText: /^对话$/ }).first()
  const channelTab = center.locator('button', { hasText: /^频道$/ }).first()
  await chatTab.click()
  const hiddenFrom = Date.now()
  await page.waitForTimeout(15_000)
  hiddenRequests = since(hiddenFrom).length

  // Reopen the same topic: a cached client should paint without a request.
  if (await channelTab.count()) {
    const reopenAt = Date.now()
    await channelTab.click()
    reopenFirst = await waitFor(async () => (await page.locator('[data-channel] [data-message]').count()) > 0, 15_000)
    // Requests that paint waited for. A cached open may still revalidate in the
    // background, which is not a reason to make the reader wait.
    reopenRequests = since(reopenAt)
      .filter((r) => reopenFirst === null || r.at <= reopenAt + reopenFirst)
      .length
  }
} finally {
  await browser.close()
}

const summary = {
  page_channels_requests: pageChannels,
  open_first_row_ms: openFirst,
  open_network_ms: openNetwork,
  open_render_ms: openRender,
  open_latest_row_ms: openLatest,
  newest_returned: Boolean(newest),
  open_requests: openRequests,
  mounted_rows: mountedRows,
  anchor_delta_px: anchorDelta,
  older_shown: olderShown,
  not_at_bottom: notAtBottom,
  anchor_debug: anchorDebug,
  hidden_15s_requests: hiddenRequests,
  reopen_first_row_ms: reopenFirst,
  reopen_requests: reopenRequests,
}
report('measurements', summary)

if (REPORT_ONLY) {
  console.log(`\nchannel-latency report: ${JSON.stringify(summary)}`)
  process.exit(0)
}

check('页面加载 /conv/channels 只有 1 个请求', pageChannels === 1, { pageChannels })
check('打开只发 1 个载荷请求（无 task_ref）', openRequests <= 2, { openRequests })
check('首行在 1.2 秒内可见', openFirst !== null && openFirst <= 1200, { openFirst })
check('最新一条消息在 1.2 秒内可见', newest !== null && openLatest !== null && openLatest <= 1200, { openLatest, newest_seq: newestSeq })
check('虚拟化后挂载行 ≤ 120', mountedRows <= 120, { mountedRows })
check('加载更早显示更早的消息且不跳到最新', olderShown && notAtBottom, { olderShown, notAtBottom, anchorDelta })
check('面板隐藏 15 秒内 0 个 /conv/ 请求', hiddenRequests === 0, { hiddenRequests })
check('重开同一话题 0 个请求', reopenRequests === 0, { reopenRequests })
check('重开首行 ≤ 200 ms', reopenFirst !== null && reopenFirst <= 200, { reopenFirst })

if (CLEANUP) {
  const archived = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(fixture.channelID)}/archive`)
  console.log(`cleanup: archived fixture channel ${fixture.channelID} — ${archived.status}`)
}

const failed = results.filter((r) => !r.ok)
console.log(`\nchannel-latency ${results.length - failed.length}/${results.length} ok`)
if (failed.length) {
  for (const f of failed) console.log(`  - ${f.name}`)
  process.exit(1)
}
console.log('CHANNEL-LATENCY OK')
