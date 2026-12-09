// Acceptance: a silent completion (no_reply) ends a channel turn cleanly.
//
//   node scripts/demo/acceptance/channel-silent.mjs
//
// The turn is simulated on purpose: the channel's members are probe ids, so no
// real agent races the test. The internal complete endpoint is called from inside
// the workspace container (it needs the shared token, which never leaves the
// deployment). Then the poll's pending map and the DOM must both be clean.
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const SSH_HOST = process.env.DEMO_SSH_HOST || 'devserver.zwm.home'
const CONTAINER = process.env.DEMO_WORKSPACE_CONTAINER || 'dev-nanosec-nanoworkspace-1'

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

/** complete posts one internal completion from inside the workspace container. */
function complete(sessionID, agentID, content, silent) {
  const body = JSON.stringify({ session_id: sessionID, agent_id: agentID, content, silent })
  const script = `wget -qO- --header="Authorization: Bearer $NANOSEC_BUS_INTERNAL_TOKEN" \
--header="Content-Type: application/json" \
--post-data='${body}' \
http://127.0.0.1:8080/internal/v1/conv/complete`
  const out = execFileSync('ssh', ['-o', 'BatchMode=yes', SSH_HOST, `docker exec -i ${CONTAINER} sh -s`], {
    input: script,
    encoding: 'utf8',
    timeout: 60_000,
  })
  return out.trim()
}

const stamp = Date.now().toString(36)
const slow = `probe-silent-a-${stamp}`
const quick = `probe-silent-b-${stamp}`
const made = await call('POST', '/api/v1/workspace/conv/channels', {
  kind: 'group', name: `验收·沉默 ${stamp}`, member_ids: [slow, quick],
})
const channelID = made.body?.channel?.id
const topic = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(channelID)}/threads`, { title: '沉默验收' })
const topicID = topic.body?.thread?.id
check('建频道与话题', Boolean(channelID && topicID), { channelID, topicID })

const post = await call('POST', `/api/v1/workspace/conv/threads/${encodeURIComponent(topicID)}/messages`, { content: '请各自处理这条消息。' })
const anchorSeq = post.body?.message?.seq ?? 0
check('一条消息投给两个成员', post.body?.delivered === 2, { delivered: post.body?.delivered })

const poll = async () => {
  const body = await call('GET', `/api/v1/workspace/conv/threads/${encodeURIComponent(topicID)}?after_seq=${anchorSeq}`)
  return body.body ?? {}
}
let body = await poll()
check('轮询载荷带 pending 表', body.pending !== undefined && Object.keys(body.pending).length === 1, { pending: body.pending })

// A silent completion appends nothing and pulls the agent off the anchor.
complete(`conv:${topicID}:${slow}:v1`, slow, '', true)
body = await poll()
check('silent 完成不产生新消息', (body.messages ?? []).length === 0, { rows: (body.messages ?? []).length })
check('silent 完成后 pending 只剩另一个', Object.keys(body.pending ?? {}).length === 1 && (Object.values(body.pending)[0] ?? []).length === 1, { pending: body.pending })

// A normal completion appends one row and clears the rest.
complete(`conv:${topicID}:${quick}:v1`, quick, '收到。', false)
body = await poll()
check('普通完成追加一条', (body.messages ?? []).length === 1, { rows: (body.messages ?? []).length })
check('普通完成后 pending 为空', Object.keys(body.pending ?? {}).length === 0, { pending: body.pending })

// The console shows neither the placeholder nor the unanswered marker.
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
  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(topicID)}`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-channel] [data-message]', { timeout: 45_000 })
  await page.waitForTimeout(1500)
  const placeholders = await page.locator('[data-channel-member-status]').count()
  const unanswered = await page.locator('[data-unanswered]').count()
  check('界面没有「正在回复」占位', placeholders === 0, { placeholders })
  check('界面没有「已记未应答」', unanswered === 0, { unanswered })
} finally {
  await browser.close()
}

const failed = results.filter((r) => !r.ok)
console.log(`\nchannel-silent ${results.length - failed.length}/${results.length} ok`)
if (failed.length) {
  for (const f of failed) console.log(`  - ${f.name}`)
  process.exit(1)
}
console.log('CHANNEL-SILENT OK')
