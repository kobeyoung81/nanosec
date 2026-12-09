// Step 4 of plans/channel-agent-batch2.md: promote an ordinary agent to super and
// demote it again, over the user-facing API the product ships.
//
//   node scripts/demo/acceptance/super-grant.mjs
//
// The check is the grant itself, not a badge: after PUT the agent's own override
// list carries the three allowances, and after DELETE it does not. Genesis must
// answer 409. Every step prints ok/FAIL; the exit is 0 only when all pass.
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

const GRANTS = ['agent_manage', 'agent_message', 'group_message']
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

const auth = (token, body) => ({
  authorization: `Bearer ${token}`,
  ...(body ? { 'content-type': 'application/json' } : {}),
})

/** last-match-wins over the composed list, exactly as the runtime resolves it. */
function effective(rules, key, fallback) {
  let action = fallback
  for (const rule of rules ?? []) {
    if (rule.pattern === key || rule.pattern === '*') action = rule.action
  }
  return action
}

const token = await login()
const get = (p) => fetch(BASE + p, { headers: auth(token) }).then(async (r) => ({ status: r.status, body: await r.text() }))
const send = (method, p, body) =>
  fetch(BASE + p, { method, headers: auth(token, body), body: body ? JSON.stringify(body) : undefined }).then(async (r) => ({
    status: r.status,
    body: await r.text(),
  }))

try {
  const me = await get('/api/user/v1/me')
  const userID = JSON.parse(me.body).user_id

  const listed = await get('/api/user/v1/me/agents')
  const agents = JSON.parse(listed.body)
  const genesis = agents.find((a) => a.kind === 'genesis')
  const ordinary = agents.find((a) => a.kind !== 'genesis' && a.type_id === 'build')
  if (!genesis || !ordinary) throw new Error('the demo account needs one genesis and one build agent')
  const agentID = encodeURIComponent(ordinary.id)

  const before = await get(`/api/user/v1/agents/${agentID}/capabilities?type_id=build`)
  const beforeRules = JSON.parse(before.body).agent_permissions ?? []
  check('授予前 agent_manage 不是 allow', effective(beforeRules, 'agent_manage', 'ask') !== 'allow', {
    rules: beforeRules.length,
  })

  const grant = await send('PUT', `/api/user/v1/agents/${agentID}/super`)
  check('PUT super → 200', grant.status === 200, { status: grant.status, body: grant.body.slice(0, 120) })

  const after = await get(`/api/user/v1/agents/${agentID}/capabilities?type_id=build`)
  const afterRules = JSON.parse(after.body).agent_permissions ?? []
  const granted = GRANTS.every((key) => effective(afterRules, key, 'ask') === 'allow')
  check('授予后三条生效为 allow', granted, {
    agent_manage: effective(afterRules, 'agent_manage', 'ask'),
    agent_message: effective(afterRules, 'agent_message', 'ask'),
    group_message: effective(afterRules, 'group_message', 'ask'),
  })

  const row = await get('/api/user/v1/me/agents')
  const flagged = JSON.parse(row.body).find((a) => a.id === ordinary.id)
  check('列表里 super=true', flagged?.super === true, { super: flagged?.super })

  const genesisRec = await send('PUT', `/api/user/v1/agents/${encodeURIComponent(genesis.id)}/super`)
  check('genesis PUT → 409', genesisRec.status === 409, { status: genesisRec.status })

  const revoke = await send('DELETE', `/api/user/v1/agents/${agentID}/super`)
  check('DELETE super → 200', revoke.status === 200, { status: revoke.status })

  const cleared = await get(`/api/user/v1/agents/${agentID}/capabilities?type_id=build`)
  const clearedRules = JSON.parse(cleared.body).agent_permissions ?? []
  const back = GRANTS.every((key) => effective(clearedRules, key, 'ask') !== 'allow')
  check('收回后三条不再是 allow', back, {
    agent_manage: effective(clearedRules, 'agent_manage', 'ask'),
    rules: clearedRules.length,
  })

  const rowAfter = await get('/api/user/v1/me/agents')
  const unflagged = JSON.parse(rowAfter.body).find((a) => a.id === ordinary.id)
  check('列表里 super 已清除', unflagged?.super !== true, { super: unflagged?.super })
  check('用的是本人账号', typeof userID === 'string' && userID.length > 0, { userID })
} catch (err) {
  check(`super-grant — ${err.message.split('\n')[0]}`, false)
}

const failed = results.filter((r) => !r.ok).length
console.log(`${failed === 0 ? 'ok  ' : 'FAIL'} super-grant ${results.length - failed}/${results.length}`)
process.exit(failed === 0 ? 0 : 1)
