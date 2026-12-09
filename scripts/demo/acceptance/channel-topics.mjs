// Acceptance: a channel's topics are reachable, closable, and carry unread.
//
//   node scripts/demo/acceptance/channel-topics.mjs
//
// API plus the console: two topics, switching, closing (and the 409 that follows
// a post into a closed topic), the unread dot after an agent answers, and the
// channel leaving the list once archived.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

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

const stamp = Date.now().toString(36)
const agents = (await call('GET', '/api/user/v1/me/agents')).body
const list = Array.isArray(agents) ? agents : agents?.agents ?? []
const agent = list.find((a) => a.status === 'running' && a.kind !== 'genesis') ?? list.find((a) => a.status === 'running')
if (!agent) throw new Error('the demo account has no running agent')

const made = await call('POST', '/api/v1/workspace/conv/channels', {
  kind: 'group', name: `验收·话题 ${stamp}`, member_ids: [agent.id],
})
const channelID = made.body?.channel?.id
check('建频道', made.status === 201, { status: made.status })
const topicA = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(channelID)}/threads`, { title: `话题 A ${stamp}` })
const topicB = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(channelID)}/threads`, { title: `话题 B ${stamp}` })
check('建两个话题', topicA.status === 201 && topicB.status === 201, { a: topicA.status, b: topicB.status })
const a = topicA.body?.thread?.id
const b = topicB.body?.thread?.id

// The topic drawer sees both and switches.
const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  await ctx.addInitScript(() => { try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ } })
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForSelector('[data-object="agent"]', { timeout: 45_000 })
  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(a)}`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-topics-trigger]', { timeout: 45_000 })
  await page.locator('[data-topics-trigger]').click()
  await page.waitForSelector('[data-topics-panel]', { timeout: 20_000 })
  const rows = await page.locator('[data-topic-row]').count()
  const current = await page.locator('[data-topic-row][data-topic-current="1"]').count()
  check('话题抽屉列出 2 个话题且标出当前', rows === 2 && current === 1, { rows, current })
  await page.locator(`[data-topic-row="${b}"] button`).first().click()
  await page.waitForFunction((id) => location.search.includes(id), b, { timeout: 15_000 }).catch(() => {})
  check('点另一个话题就切过去', (await page.evaluate(() => location.search)).includes(b), { search: await page.evaluate(() => location.search) })
} finally {
  await browser.close()
}

// Close B: the API refuses a post afterwards.
const closed = await call('POST', `/api/v1/workspace/conv/threads/${encodeURIComponent(b)}/close`)
check('关闭话题', closed.status === 200, { status: closed.status })
const rejected = await call('POST', `/api/v1/workspace/conv/threads/${encodeURIComponent(b)}/messages`, { content: 'should fail' })
check('关闭后发言 409', rejected.status === 409, { status: rejected.status })

// Unread: the reader's own post marks read; the agent's answer pushes the topic
// past the mark, so the list reports unread until the topic is read again.
const posted = await call('POST', `/api/v1/workspace/conv/threads/${encodeURIComponent(a)}/messages`, { content: '请用一句话回复收到。' })
check('在 A 里发一条', posted.status === 201, { status: posted.status })
const wantSeq = posted.body?.message?.seq ?? 0
const deadline = Date.now() + 180_000
let unread = false
let after = null
let topicANext = 0
while (Date.now() < deadline) {
  const detail = await call('GET', `/api/v1/workspace/conv/threads/${encodeURIComponent(a)}`)
  const rows = detail.body?.messages ?? []
  topicANext = detail.body?.thread?.next_seq ?? 0
  const answered = rows.some((row) => row.author_kind === 'agent' && row.seq > wantSeq)
  if (answered) {
    const channels = await call('GET', '/api/v1/workspace/conv/channels?expand=members,topic')
    after = (channels.body?.channels ?? []).find((row) => row.id === channelID)
    unread = Boolean(after?.unread)
    break
  }
  await new Promise((r) => setTimeout(r, 4_000))
}
check('agent 回复后列表显示未读', unread, { unread })
if (after) {
  const mark = await call('POST', `/api/v1/workspace/conv/threads/${encodeURIComponent(a)}/read`, { seq: topicANext })
  const channels = await call('GET', '/api/v1/workspace/conv/channels?expand=members,topic')
  const now = (channels.body?.channels ?? []).find((row) => row.id === channelID)
  const after = await call('GET', `/api/v1/workspace/conv/threads/${encodeURIComponent(a)}`)
  check('标记已读后未读消失', now?.unread === false, {
    unread: now?.unread,
    mark_status: mark.status,
    marked_seq: topicANext,
    thread_next_seq: after.body?.thread?.next_seq,
    message_seqs: (after.body?.messages ?? []).map((m) => m.seq),
    last_read_seq: now?.last_read_seq,
    latest_next_seq: now?.latest_topic?.next_seq,
  })
}

// Archive: the channel leaves the list.
const archived = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(channelID)}/archive`)
check('归档频道', archived.status === 200, { status: archived.status })
const channels = await call('GET', '/api/v1/workspace/conv/channels')
check('归档后列表不再出现', !(channels.body?.channels ?? []).some((row) => row.id === channelID), {})

const failed = results.filter((r) => !r.ok)
console.log(`\nchannel-topics ${results.length - failed.length}/${results.length} ok`)
if (failed.length) {
  for (const f of failed) console.log(`  - ${f.name}`)
  process.exit(1)
}
console.log('CHANNEL-TOPICS OK')
