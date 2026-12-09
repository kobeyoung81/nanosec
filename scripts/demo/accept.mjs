// The goal's acceptance run: one command, one free account, one channel.
//
//   node accept.mjs                       # against the dev site
//   node accept.mjs --base http://... --label accept-1130
//
// It registers its own account (dev needs no invitation), builds the smallest
// world the feature needs — one genesis agent, five ordinary ones, a 1+6 channel —
// then checks the three things that are easy to get wrong and expensive to notice
// later: the ledger (exactly one human message), the placeholders (one per agent
// member), and that pausing a member actually stops delivery.
//
// Every check prints ok/FAIL and the process exits 0 only when all of them pass.
// It never reads the database and never needs an internal token: everything below
// is what a user can see through the public API and the console.
import { chromium } from 'playwright'
import sharp from 'sharp'
import fs from 'node:fs'
import path from 'node:path'
import { api, U } from './lib/api.mjs'
import { pageText } from './lib/browser.mjs'

const argv = process.argv.slice(2)
const arg = (name, fallback) => {
  const i = argv.findIndex((a) => a === `--${name}` || a.startsWith(`--${name}=`))
  if (i < 0) return fallback
  const raw = argv[i]
  if (raw.includes('=')) return raw.slice(raw.indexOf('=') + 1)
  return argv[i + 1] && !argv[i + 1].startsWith('--') ? argv[i + 1] : true
}

const BASE = String(arg('base', process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn')).replace(/\/$/, '')
const LABEL = String(arg('label', `accept-${new Date().toISOString().slice(5, 16).replace(/[-:T]/g, '')}`))
const OUT = path.join('out', 'shots', LABEL)

const stamp = Date.now().toString(36)
const EMAIL = `accept.${stamp}@nanosec.dev`
const PASSWORD = `Accept-${stamp}-2026`

const results = []
const ok = (name, detail) => {
  results.push({ name, ok: true })
  console.log(`ok   ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}
const fail = (name, detail) => {
  results.push({ name, ok: false })
  console.log(`FAIL ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}
const check = (name, condition, detail) => (condition ? ok(name, detail) : fail(name, detail))

/** A stage that must not take the whole run down: a missing endpoint is a FAIL. */
async function stage(name, fn) {
  try {
    return await fn()
  } catch (err) {
    fail(`${name} — ${err.message.split('\n')[0]}`)
    return null
  }
}

async function register(base, email, password) {
  const res = await fetch(`${base}/api/v1/auth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email, password }),
  })
  const text = await res.text()
  if (!res.ok) throw new Error(`register ${res.status}: ${text.slice(0, 200)}`)
  return JSON.parse(text)
}

/** DELETE that answers the status instead of throwing, so 409 is a value. */
async function deleteStatus(accessToken, pathName) {
  const res = await fetch(BASE + pathName, {
    method: 'DELETE',
    headers: { authorization: `Bearer ${accessToken}` },
  })
  return { status: res.status, body: await res.text() }
}

async function rawStatus(accessToken, method, pathName, body) {
  const res = await fetch(BASE + pathName, {
    method,
    headers: {
      authorization: `Bearer ${accessToken}`,
      ...(body ? { 'content-type': 'application/json' } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  return { status: res.status, text: await res.text() }
}

async function inkRatio(file) {
  const { data } = await sharp(file)
    .flatten({ background: '#ffffff' })
    .greyscale()
    .raw()
    .toBuffer({ resolveWithObject: true })
  const paper = data[0]
  let ink = 0
  for (let i = 0; i < data.length; i += 1) if (Math.abs(data[i] - paper) > 12) ink += 1
  return +((ink / data.length) * 100).toFixed(2)
}

// ── 1. the account ────────────────────────────────────────────────────────────
console.log(`accept: ${BASE}  label=${LABEL}`)
const reg = await stage('register a free account', () => register(BASE, EMAIL, PASSWORD))
const access = reg?.access_token
if (!access) {
  console.log('\nFAILED at registration; nothing else can run.')
  process.exit(1)
}
const client = api(BASE, access)

// ── 2. genesis: exactly one, undeletable ──────────────────────────────────────
/** The portal answers a bare array; accept the wrapped shape too. */
const asAgents = (payload) => (Array.isArray(payload) ? payload : payload?.agents ?? [])

const fleet = await stage('me/agents answers', () => client.get(`${U.user}/me/agents`))
const agents = asAgents(fleet)
const genesis = agents.filter((a) => a.kind === 'genesis')
if (fleet) {
  check('恰好 1 个 agent，且是 genesis', agents.length === 1 && genesis.length === 1, {
    total: agents.length,
    genesis: genesis.map((a) => ({ id: a.id, type: a.type_id, name: a.display_name })),
  })
  if (genesis.length === 1) {
    check(
      'genesis 是 build 模式的 NanoSec',
      genesis[0].type_id === 'build' && genesis[0].display_name === 'NanoSec',
      { type: genesis[0].type_id, name: genesis[0].display_name },
    )
    const del = await stage('DELETE genesis answers', () =>
      deleteStatus(access, `${U.user}/agents/${encodeURIComponent(genesis[0].id)}`),
    )
    if (del) {
      check('genesis 删不掉（409）', del.status === 409, { status: del.status })
      check('409 的 body 指明 genesis', /genesis agent cannot be deleted/.test(del.body), {
        body: del.body.slice(0, 120),
      })
    }
  }
}

// ── 3. quota: five ordinary agents, the sixth refused ─────────────────────────
const created = []
if (fleet) {
  for (let i = 1; i <= 5; i += 1) {
    const made = await stage(`create agent ${i}`, () =>
      client.post(`${U.user}/agents`, { display_name: `验收助手 ${i}`, type_id: 'build' }),
    )
    if (made?.id) created.push(made.id)
  }
  check('五个普通 agent 建成功', created.length === 5, { created: created.length })
  const sixth = await stage('create the sixth answers', () =>
    rawStatus(access, 'POST', `${U.user}/agents`, { display_name: '第六个', type_id: 'build' }),
  )
  if (sixth) check('第 6 个被配额拒绝（409）', sixth.status === 409, { status: sixth.status })
  const after = await stage('me/agents after creation', () => client.get(`${U.user}/me/agents`))
  check('最终 6 个 agent（1 genesis + 5 普通）', asAgents(after).length === 6, {
    total: asAgents(after).length,
  })
}

// ── 4. the channel: 1 human + 6 agents (the conversation domain) ──────────────
// Channels, topics and their ledger live in nanoworkspace since the 2026-12
// move; the bus keeps only the pipe. Nginx sends /api/v1/workspace/ there.
const members = [...genesis.map((a) => a.id), ...created]
const made = await stage('create the channel', () =>
  client.post(`${U.workspace}/conv/channels`, { kind: 'group', name: '验收频道', member_ids: members }),
)
const channelID = made?.channel?.id ?? null
if (made) {
  const detail = await client
    .get(`${U.workspace}/conv/channels/${encodeURIComponent(channelID)}`)
    .catch(() => null)
  check('频道有 7 个成员（1 人 + 6 agent）', (detail?.members ?? []).length === 7, {
    members: (detail?.members ?? []).length,
  })
}

const topic = channelID
  ? await stage('open the topic', () =>
      client.post(`${U.workspace}/conv/channels/${encodeURIComponent(channelID)}/threads`, { title: '验收话题' }),
    )
  : null
const threadID = topic?.thread?.id ?? null

if (threadID) {
  const readLedger = () => client.get(`${U.workspace}/conv/threads/${encodeURIComponent(threadID)}`)
  const sent = await stage('send one human message', () =>
    client.post(`${U.workspace}/conv/threads/${encodeURIComponent(threadID)}/messages`, {
      content: '大家好，请各自说一下今天在做什么。',
    }),
  )
  check('一条人类消息投给 6 个 agent', sent?.delivered === 6, { delivered: sent?.delivered })
  let ledger = await stage('read the ledger', readLedger)
  if (ledger) {
    const human = (ledger.messages ?? []).filter((m) => m.author_kind === 'human')
    check('账本只 +1 条人类消息', human.length === 1, {
      human: human.length,
      total: (ledger.messages ?? []).length,
    })
  }
  // Agents answer on their own; give them the same budget a person would.
  const deadline = Date.now() + 180_000
  while (Date.now() < deadline) {
    ledger = await readLedger().catch(() => ledger)
    if ((ledger?.messages ?? []).some((m) => m.author_kind === 'agent')) break
    await new Promise((r) => setTimeout(r, 4000))
  }
  check('至少 1 个 agent 回帖', (ledger?.messages ?? []).some((m) => m.author_kind === 'agent'), {
    agentMessages: (ledger?.messages ?? []).filter((m) => m.author_kind === 'agent').length,
  })
  // A finished turn clears the message's pending list, and the "replying" rows
  // read exactly that field — an empty list is what "everyone is done" means.
  const settled = Date.now() + 120_000
  while (Date.now() < settled) {
    if ((ledger?.messages ?? []).every((m) => (m.pending_agents ?? []).length === 0)) break
    await new Promise((r) => setTimeout(r, 4000))
    ledger = await readLedger().catch(() => ledger)
  }
  check(
    '回帖后 pending_agents 归零',
    (ledger?.messages ?? []).every((m) => (m.pending_agents ?? []).length === 0),
    { stillPending: (ledger?.messages ?? []).filter((m) => (m.pending_agents ?? []).length > 0).map((m) => m.id) },
  )

  // The brake is per member now (协作设计 §6.4): a paused member is never
  // delivered to, and resuming replays nothing. There is no topic-wide mute in
  // the conversation domain — pause is what the roster offers.
  const pausedAgent = members[0]
  const countOf = (l, id) => (l?.messages ?? []).filter((m) => m.author_id === id).length
  const pausedBefore = countOf(ledger, pausedAgent)

  await stage('pause one member', () =>
    client.put(
      `${U.workspace}/conv/threads/${encodeURIComponent(threadID)}/members/${encodeURIComponent(pausedAgent)}/pause`,
      {},
    ),
  )
  const pausedChannel = await client
    .get(`${U.workspace}/conv/channels/${encodeURIComponent(channelID)}`)
    .catch(() => null)
  const pausedRow = (pausedChannel?.members ?? []).find((m) => m.member_id === pausedAgent)
  check('暂停后该成员的 muted_at 非空', Boolean(pausedRow?.muted_at), { muted_at: pausedRow?.muted_at ?? null })

  const atPost = await stage('@ the paused member', () =>
    client.post(`${U.workspace}/conv/threads/${encodeURIComponent(threadID)}/messages`, {
      content: `<@${pausedAgent}> 你在吗？`,
      mentions: [pausedAgent],
    }),
  )
  check('暂停成员不投递（delivered=5）', atPost?.delivered === 5, { delivered: atPost?.delivered })
  check(
    '那条消息的 pending_agents 不含暂停成员',
    !(atPost?.message?.pending_agents ?? []).includes(pausedAgent),
    { pending: atPost?.message?.pending_agents ?? [] },
  )

  // Give the other five the same budget, then check the paused one never spoke.
  await new Promise((r) => setTimeout(r, 20_000))
  const afterAt = await readLedger().catch(() => null)
  check('暂停期间该成员没有回帖', countOf(afterAt, pausedAgent) === pausedBefore, {
    before: pausedBefore,
    after: countOf(afterAt, pausedAgent),
  })

  await stage('resume', () =>
    client.del(
      `${U.workspace}/conv/threads/${encodeURIComponent(threadID)}/members/${encodeURIComponent(pausedAgent)}/pause`,
    ),
  )
  await new Promise((r) => setTimeout(r, 5_000))
  const resumed = await readLedger().catch(() => null)
  check('解禁不补投', countOf(resumed, pausedAgent) === pausedBefore, {
    before: pausedBefore,
    after: countOf(resumed, pausedAgent),
  })

  // Leave the channel quiet before the console stage: an agent that finishes
  // after the next send would settle a placeholder the DOM counts.
  const quiet = Date.now() + 120_000
  let last = resumed
  while (Date.now() < quiet) {
    if ((last?.messages ?? []).every((m) => (m.pending_agents ?? []).length === 0)) break
    await new Promise((r) => setTimeout(r, 4000))
    last = await readLedger().catch(() => last)
  }
  check(
    '第二轮也已收尾（pending 清空）',
    (last?.messages ?? []).every((m) => (m.pending_agents ?? []).length === 0),
    { stillPending: (last?.messages ?? []).filter((m) => (m.pending_agents ?? []).length > 0).map((m) => m.id) },
  )
}

// ── 5. the console: 14 assertions and six screenshots ────────────────────────
const browser = await chromium.launch({ args: ['--no-sandbox'] })
const domChecks = []
const domCheck = (name, condition, detail) => {
  domChecks.push({ name, ok: Boolean(condition) })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}

const shots = []
async function shoot(page, name) {
  fs.mkdirSync(OUT, { recursive: true })
  const file = path.join(OUT, `${name}.png`)
  await page.mouse.move(4, 4)
  // The channel pane polls every 3s; a screenshot taken the instant a layout
  // switch lands catches an empty transcript and the ink check fails on a page
  // that is fine a second later. Two seconds also covers a busy host, where the
  // first paint of a newly created channel arrives later than usual.
  await page.waitForTimeout(2000)
  await page.screenshot({ path: file })
  const ink = await inkRatio(file)
  const size = Math.round(fs.statSync(file).size / 1024)
  shots.push({ name, ink, size })
  console.log(`     shot ${name.padEnd(18)} ink ${String(ink).padStart(5)}%  ${size} KB`)
}

try {
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    locale: 'zh-CN',
    reducedMotion: 'reduce',
  })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()

  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('input[type=email]', { timeout: 30_000 })
  await page.fill('input[type=email]', EMAIL)
  await page.fill('input[type=password]', PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForURL(/\/agent/, { timeout: 60_000 })
  await page.waitForSelector('[data-object="agent"]', { timeout: 30_000 })
  await page.waitForTimeout(1500)

  // 1–3: the sidebar's objects.
  const objects = await page.locator('[data-object="agent"]').count()
  domCheck('[data-object] 计数 = 6', objects === 6, { objects })
  const pinned = await page.locator('[data-object-section="pinned"] [data-object="agent"]').count()
  domCheck('新账号没有置顶段', pinned === 0, { pinned })
  const expand = page.locator('[data-agent-expand]').first()
  await expand.click().catch(() => {})
  await page.waitForTimeout(1500)
  const inline = await page.locator('[data-inline-session]').count()
  // The list opens with 新会话 as its first row, and its footer offers "show
  // all" (or "load more" once expanded) — one action, not two.
  const inlineNewFirst = await page
    .locator('[data-inline-sessions] > *')
    .first()
    .evaluate((el) => el.hasAttribute('data-inline-new'))
  const inlineActions = await page.locator('[data-inline-actions] button').count()
  domCheck('行内展开 ≤3 条 + 新会话首行 + 1 个动作', inline <= 3 && inlineNewFirst && inlineActions <= 1, {
    inline,
    inlineNewFirst,
    inlineActions,
  })
  await expand.click().catch(() => {})

  // 4: chat keeps its mode switch.
  await page.locator('[data-agent-row]').first().click()
  await page.waitForTimeout(1500)
  const modeSwitch = await page.getByText(/^(构建|Build)$/).count()
  domCheck('单聊仍有「构建」模式', modeSwitch > 0, { modeSwitch })

  // 5–11: the channel.
  if (threadID) {
    await page.goto(`${BASE}/agent?thread=${encodeURIComponent(threadID)}`, { waitUntil: 'domcontentloaded' })
    await page.waitForTimeout(3000)
    // Visibility, not presence: an open channel covers the single-agent panes
    // rather than unmounting them (their sockets must survive), so the chat's mode
    // switch is still in the DOM — hidden. "The channel has no mode switch" is
    // about what the reader sees.
    const channelMode = await page.getByText(/^(构建|规划|Build|Plan)$/).evaluateAll((els) =>
      els.filter((el) => el.offsetParent !== null && getComputedStyle(el).visibility !== 'hidden').length)
    domCheck('频道里没有「构建/规划」切换器', channelMode === 0, { channelMode })

    const authors = await page.locator('[data-author]').count()
    const bubbles = await page.locator('[data-message]').count()
    domCheck('每条消息都有 [data-author]', bubbles > 0 && authors === bubbles, { authors, bubbles })

    // A placeholder only exists while a turn is running, so it has to be observed
    // from the send that starts it — not after the agents have finished.
    const composer = page.locator('[data-channel] textarea').first()
    let placeholders = 0
    if (await composer.count()) {
      await composer.fill('请各自用一句话说明今天在做什么，不要用工具。')
      await composer.press('Enter')
      for (let i = 0; i < 24; i += 1) {
        const seen = await page.locator('[data-channel-member-status]').count()
        placeholders = Math.max(placeholders, seen)
        if (placeholders === 6) break
        await page.waitForTimeout(500)
      }
    }
    domCheck('6 个「正在回复」占位', placeholders === 6, { placeholders })

    const unanswered = await page.locator('[data-unanswered]').count()
    domCheck('界面出现「已记未应答」', unanswered >= 1, { unanswered })

    // The roster is a drawer under the group header now: open it, then count.
    // Scoped to the drawer, because the old inline roster under the composer is
    // gone and an unscoped count would also see the hidden single-agent panes.
    await page.getByRole('button', { name: /打开成员列表|Open the member list/ }).first().click()
    await page.waitForSelector('[data-channel-members-panel]', { timeout: 20_000 })
    const memberRows = await page.locator('[data-channel-members-panel] [data-member-row]').count()
    domCheck('成员抽屉 7 人', memberRows === 7, { memberRows })

    // The brake is per member: pause one from the drawer and read the switch
    // back. There is no topic-wide mute in the conversation domain.
    await page.locator('[data-member-pause="off"]').first().click().catch(() => {})
    await page.waitForTimeout(1500)
    const pausedSwitches = await page.locator('[data-member-pause="on"]').count()
    domCheck('成员抽屉里可暂停（开关变 on）', pausedSwitches >= 1, { pausedSwitches })
    await page.keyboard.press('Escape')
    const composerEnabled = await page.locator('textarea').first().isEnabled().catch(() => false)
    domCheck('暂停时输入框仍可用', composerEnabled, { composerEnabled })

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    domCheck('1440 无横向溢出', overflow <= 0, { overflow })

    await shoot(page, 'channel-1440')
    await page.setViewportSize({ width: 1180, height: 720 })
    await page.waitForTimeout(1200)
    await shoot(page, 'channel-1180')
  }

  // 12–14: the phone.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.waitForTimeout(1500)
  // The phone's bottom bar is the workbench's horizontal ActivityBar: one
  // [data-plugin-id] button per panel, 36px each (see ActivityBar.tsx).
  const bar = page.locator('[data-plugin-id]')
  const icons = await bar.count()
  const narrowest = icons
    ? await bar.evaluateAll((els) => Math.min(...els.map((el) => el.getBoundingClientRect().width)))
    : 0
  const phoneOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  // The bar mirrors the open tab set (six by default), not every panel: what
  // matters is that each icon clears the 32px touch floor and nothing overflows.
  domCheck('手机底栏图标 ≥32px 且不溢出', icons >= 5 && narrowest >= 32 && phoneOverflow <= 0, {
    icons,
    narrowest: Math.round(narrowest),
    overflow: phoneOverflow,
  })
  await shoot(page, 'channel-390')

  await page.setViewportSize({ width: 375, height: 667 })
  await page.waitForTimeout(1200)
  // The pane shows [data-transcript] once it has messages and [data-welcome]
  // while it is empty; both are the same area, so measure whichever is mounted.
  const messageArea = await page.evaluate(() => {
    const el = document.querySelector('[data-transcript], [data-welcome]')
    return el ? Math.round(el.getBoundingClientRect().height) : 0
  })
  domCheck('375×667 消息区 ≥280px', messageArea >= 280, { messageArea })
  await shoot(page, 'channel-375')

  // Back to the desktop chat for the last two shots.
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(2500)
  await shoot(page, 'chat-1440')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.waitForTimeout(1200)
  await shoot(page, 'chat-390')

  // The channel is real product surface: a person has to be able to read it.
  if (threadID) {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${BASE}/agent?thread=${encodeURIComponent(threadID)}`, { waitUntil: 'domcontentloaded' })
    await page.waitForTimeout(2000)
    const text = await pageText(page)
    check('频道正文可读（不是一片空壳）', text.length > 120, { chars: text.length })
  }

  await browser.close()
} catch (err) {
  fail(`console stage — ${err.message.split('\n')[0]}`)
  await browser.close().catch(() => {})
}

// ── 6. verdict ────────────────────────────────────────────────────────────────
for (const shot of shots) {
  check(`截图 ${shot.name} ink ≥ 3%`, shot.ink >= 3, { ink: shot.ink, size: shot.size })
}

const domOk = domChecks.filter((c) => c.ok).length
console.log(`\nDOM assertions: ${domOk}/${domChecks.length} ok`)
check('14 条 DOM 断言全为 ok', domChecks.length === 14 && domOk === 14, {
  total: domChecks.length,
  ok: domOk,
})

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks ok — account ${EMAIL}, label ${LABEL}`)
if (failed.length) {
  console.log('failed:')
  for (const f of failed) console.log(`  - ${f.name}`)
  process.exit(1)
}
console.log('ACCEPT')
