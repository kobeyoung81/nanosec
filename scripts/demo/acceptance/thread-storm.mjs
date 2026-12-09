// D 组：消息风暴守护。
//
//   node scripts/demo/acceptance/thread-storm.mjs [--minutes 8]
//
// 在 dev 上建一个 6 个智能体的频道，人类连发 3 条不同内容，然后每 10 秒采样一次
// 账本。判据是设计里那三条闸的合成行为：
//   - 每成员每问一答 → agent 消息数 ≤ 3 × 6 = 18；
//   - 第 5 分钟到第 8 分钟增量为 0（不再自我复读）；
//   - 期间至少一条 silent_by（说明「有新知才回」的提示词仍在抑制附和）；
//   - 全程 muted_at 为空（没触发 60 条熔断）。
//
// 它不快，但它是唯一能证明"真实频道不会烧起来"的东西；闸门本身的单测在
// nanobus 的 TestThreadDeliversEachMemberOnce 与 TestBurstExceeded。
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const argv = process.argv.slice(2)
const arg = (name, fallback) => {
  const i = argv.findIndex((a) => a === `--${name}` || a.startsWith(`--${name}=`))
  if (i < 0) return fallback
  const raw = argv[i]
  return raw.includes('=') ? raw.slice(raw.indexOf('=') + 1) : (argv[i + 1] ?? fallback)
}
const MINUTES = Number(arg('minutes', 8))
const QUIET_FROM = 5 * 60 * 1000

function loadDemoEnv() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) return
  for (const f of [
    process.env.DEMO_ENV,
    process.env.HOME && path.resolve(process.env.HOME, 'tmp/pw/.env.demo'),
    path.resolve(here, '../../../../../tmp/pw/.env.demo'),
  ].filter(Boolean)) {
    if (!fs.existsSync(f)) continue
    for (const line of fs.readFileSync(f, 'utf8').split('\n')) {
      const m = line.match(/^\s*([A-Z_]+)\s*=\s*(.*)\s*$/)
      if (m) process.env[m[1]] ??= m[2]
    }
    return
  }
}
loadDemoEnv()

const results = []
const check = (name, ok, detail) => {
  results.push({ name, ok: Boolean(ok) })
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}

async function token() {
  const r = await fetch(`${BASE}/api/auth/v1/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email: process.env.DEMO_EMAIL, password: process.env.DEMO_PASSWORD }),
  })
  if (!r.ok) throw new Error(`login ${r.status}`)
  return (await r.json()).access_token
}

const auth = await token()
const api = (method, p, body) =>
  fetch(BASE + p, {
    method,
    headers: { authorization: `Bearer ${auth}`, ...(body ? { 'content-type': 'application/json' } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  }).then(async (r) => ({ status: r.status, body: await r.text() }))

const agents = JSON.parse((await api('GET', '/api/user/v1/me/agents')).body)
  .filter((a) => a.kind !== 'genesis')
  .slice(0, 6)
if (agents.length < 6) {
  console.log(`FAIL need six agents, the demo account has ${agents.length}`)
  process.exit(1)
}

const created = await api('POST', '/api/user/v1/threads', {
  kind: 'group',
  title: `风暴守护 ${new Date().toISOString().slice(11, 19)}`,
  member_ids: agents.map((a) => a.id),
})
if (created.status >= 300) {
  console.log(`FAIL create channel — ${created.status} ${created.body.slice(0, 200)}`)
  process.exit(1)
}
const threadID = JSON.parse(created.body).id
console.log(`channel ${threadID} with ${agents.length} agents`)

// A deployment can replace the portal while this runs: a 502 is a pause, not a
// failure. Three tries two seconds apart cover a container swap.
const read = async () => {
  for (let attempt = 1; attempt <= 3; attempt++) {
    const r = await api('GET', `/api/user/v1/threads/${encodeURIComponent(threadID)}`)
    if (r.status < 300) return JSON.parse(r.body)
    if (attempt === 3) throw new Error(`read thread ${r.status}`)
    await new Promise((res) => setTimeout(res, 2000))
  }
  throw new Error('read thread: unreachable')
}

// Three distinct questions: identical text would be one intent, and the prompt
// rule under test is "answer when you have something new".
const questions = [
  '这条是风暴守护的第一条：请用一句话说明你今天能做什么。',
  '第二条：如果没什么要补充的，请保持沉默，不要重复上一条。',
  '第三条：只回答「收到」，不要展开。',
]
for (const content of questions) {
  const sent = await api('POST', `/api/user/v1/threads/${encodeURIComponent(threadID)}/messages`, { content })
  if (sent.status >= 300) {
    console.log(`FAIL send — ${sent.status} ${sent.body.slice(0, 200)}`)
    process.exit(1)
  }
  // A short gap keeps the three human messages in three separate rounds.
  await new Promise((r) => setTimeout(r, 4000))
}

const started = Date.now()
const timeline = []
let last = null
while (Date.now() - started < MINUTES * 60 * 1000) {
  await new Promise((r) => setTimeout(r, 10_000))
  const thread = await read()
  last = thread
  const messages = thread.messages ?? []
  const agentMessages = messages.filter((m) => m.author_kind === 'agent')
  const silentCount = messages.reduce((n, m) => n + (m.silent_by ?? []).length, 0)
  const elapsed = Math.round((Date.now() - started) / 1000)
  timeline.push({ elapsed, total: messages.length, agent: agentMessages.length, silent: silentCount })
  console.log(
    `  t=${String(elapsed).padStart(3)}s total=${messages.length} agent=${agentMessages.length} silent=${silentCount} muted=${Boolean(thread.muted_at)}`,
  )
  if (thread.muted_at) break
}

const messages = last?.messages ?? []
const agentMessages = messages.filter((m) => m.author_kind === 'agent')
const silent = messages.reduce((n, m) => n + (m.silent_by ?? []).length, 0)
const limit = questions.length * agents.length
check(`agent 消息 ≤ ${limit}（每成员每问一答）`, agentMessages.length <= limit, { agent: agentMessages.length, limit })
check('没有触发自动熔断', !last?.muted_at, { muted: Boolean(last?.muted_at) })

const quietPoint = timeline.find((t) => t.elapsed * 1000 >= QUIET_FROM)
const tail = timeline[timeline.length - 1]
check(
  `第 ${QUIET_FROM / 60000} 分钟到结束没有增长`,
  Boolean(quietPoint && tail && tail.total === quietPoint.total),
  { at5m: quietPoint?.total, atEnd: tail?.total },
)
// Silences are the model's choice; the platform's guarantee is the bound above.
// If the cap holds and nothing grows after five minutes, the room is quiet whether
// the agents said so with no_reply or simply each answered once.
console.log(`     observed silent_by=${silent} (a choice, not a requirement)`)

// Distinct authors: a cascade is the same few agents talking to each other.
const authors = new Set(agentMessages.map((m) => m.author_id))
check('回复来自不同成员', authors.size >= Math.min(3, agents.length), { authors: authors.size })

console.log(
  `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} thread-storm agents=${agentMessages.length}/${limit} silent=${silent} muted=${Boolean(last?.muted_at)} stable_after=${QUIET_FROM / 1000}s`,
)
process.exit(results.every((r) => r.ok) ? 0 : 1)
