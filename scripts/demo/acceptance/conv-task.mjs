// Acceptance: a topic carries at most one task (the doc's task_ref), the second
// task is refused, and the goal's ending is written back into the topic.
//
//   node scripts/demo/acceptance/conv-task.mjs
//
// It registers nothing: it uses the demo account from tmp/pw/.env.demo (or
// DEMO_EMAIL/DEMO_PASSWORD), creates a fresh channel so a re-run never collides
// with an earlier task, and cancels the goal it creates as soon as the link is
// proven. Every check prints ok/FAIL; the process exits 1 if any fails.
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
  return { status: res.status, body: json, text }
}

const stamp = Date.now().toString(36)
const agents = (await call('GET', '/api/user/v1/me/agents')).body
const list = Array.isArray(agents) ? agents : agents?.agents ?? []
const agent = list.find((a) => a.status === 'running') ?? list[0]
if (!agent) throw new Error('the demo account has no agent')
console.log(`account ${process.env.DEMO_EMAIL} agent ${agent.display_name} (${agent.id})`)

// 1. a fresh channel and topic, plus one human message so the process drawer
//    has an anchor to hang off.
const made = await call('POST', '/api/v1/workspace/conv/channels', {
  kind: 'group', name: `验收·任务 ${stamp}`, member_ids: [agent.id],
})
check('建频道', made.status === 201, { status: made.status })
const channelID = made.body?.channel?.id
const topic = await call('POST', `/api/v1/workspace/conv/channels/${encodeURIComponent(channelID)}/threads`, {
  title: '任务引用',
})
check('开话题', topic.status === 201, { status: topic.status })
const topicID = topic.body?.thread?.id
const posted = await call('POST', `/api/v1/workspace/conv/threads/${encodeURIComponent(topicID)}/messages`, {
  content: '验收：这个话题接下来会挂一个任务。',
})
check('发一条人类消息', posted.status === 201, { status: posted.status })

// 2. the goal claims the topic.
const goal = await call('POST', '/api/v1/workspace/goals', {
  agent_id: agent.id,
  session_key: `conv:${topicID}:${agent.id}`,
  title: `验收任务 ${stamp}`,
  condition: '这个话题的 task_ref 等于本任务 id，且第二个任务被拒绝。',
  max_rounds: 1,
  max_minutes: 1,
})
check('创建任务', goal.status === 200 && Boolean(goal.body?.id), { status: goal.status })
const goalID = goal.body?.id
// Stop it at once: the acceptance is the link and the write-back, not a round.
await call('POST', `/api/v1/workspace/goals/${encodeURIComponent(goalID)}/cancel`)

const afterCreate = await call('GET', `/api/v1/workspace/conv/threads/${encodeURIComponent(topicID)}`)
check('话题 task_ref = 任务 id', afterCreate.body?.thread?.task_ref === goalID, {
  task_ref: afterCreate.body?.thread?.task_ref,
  goal_id: goalID,
})

// 3. the second goal on the same topic is refused.
const second = await call('POST', '/api/v1/workspace/goals', {
  agent_id: agent.id,
  session_key: `conv:${topicID}:${agent.id}`,
  title: `第二个任务 ${stamp}`,
  condition: '这不该被创建。',
  max_rounds: 1,
  max_minutes: 1,
})
check('同话题第二个任务 409', second.status === 409, { status: second.status })
check('409 指明已有任务', second.body?.goal_id === goalID, { goal_id: second.body?.goal_id })

// 4. the ending is written back into the topic.
const deadline = Date.now() + 120_000
let status = goal.body?.status
while (Date.now() < deadline) {
  const now = await call('GET', `/api/v1/workspace/goals/${encodeURIComponent(goalID)}`)
  status = now.body?.status
  if (status === 'cancelled') break
  await new Promise((r) => setTimeout(r, 4000))
}
check('任务到达 cancelled', status === 'cancelled', { status })
const finalRows = await call('GET', `/api/v1/workspace/conv/threads/${encodeURIComponent(topicID)}`)
const notes = (finalRows.body?.messages ?? []).filter((m) => m.kind === 'system')
check('话题里出现终态系统消息', notes.some((m) => String(m.content).includes(`验收任务 ${stamp}`)), {
  notes: notes.map((m) => m.content),
})

// 5. the header shows the task chip, and the process entry exists.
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
  await page.waitForSelector('[data-channel]', { timeout: 45_000 })
  let chip = 0
  let text = ''
  for (let i = 0; i < 25; i += 1) {
    chip = await page.locator('[data-task-chip]').count()
    if (chip > 0) break
    await page.waitForTimeout(1000)
  }
  if (chip > 0) text = (await page.locator('[data-task-chip]').first().textContent()) ?? ''
  check('频道头有任务 chip', chip === 1 && text.includes('任务'), { chip, text: text.trim() })
  const processEntries = await page.locator('[data-process-open]').count()
  check('频道头有「过程」入口', processEntries >= 1, { processEntries })
  await page.screenshot({ path: path.join(here, '..', 'out', 'shots', `conv-task-${stamp}.png`) }).catch(() => {})
} finally {
  await browser.close()
}

const failed = results.filter((r) => !r.ok)
console.log(`\nconv-task ${results.length - failed.length}/${results.length} ok`)
if (failed.length) {
  console.log('failed:')
  for (const f of failed) console.log(`  - ${f.name}`)
  process.exit(1)
}
console.log('CONV-TASK OK')
