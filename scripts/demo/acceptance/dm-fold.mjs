// Acceptance: the channel list keeps its group chats visible and folds the
// agent-to-agent direct messages into one group at its foot.
//
//   node scripts/demo/acceptance/dm-fold.mjs           # the folded list, both shapes
//   node scripts/demo/acceptance/dm-fold.mjs --scale   # 195 channels + 5 DMs
//
// Two fresh accounts, because the shape of the list is the thing under test: one
// account has channels and no DM (the group must not appear at all), the other
// has both. The DMs are made the only way the product makes them — a real turn
// that calls the agent_message tool — so a missing DM fails the run instead of
// passing quietly.
import { chromium } from 'playwright'

import { api, token, U } from '../lib/api.mjs'
import { login, openAgent, sendTurn } from '../lib/browser.mjs'

const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const SCALE = process.argv.includes('--scale')

const results = []
const check = (name, condition, detail) => {
  results.push({ name, ok: Boolean(condition) })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}
const fail = (name, detail) => {
  check(name, false, detail)
  throw new Error(name)
}

// ---- accounts -------------------------------------------------------------

async function register(label) {
  const stamp = Date.now().toString(36) + Math.random().toString(36).slice(2, 6)
  const email = `accept.dmfold.${label}.${stamp}@nanosec.dev`
  const password = `Accept-${stamp}-2026`
  const res = await fetch(`${BASE}/api/v1/auth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email, password, display_name: `折叠验收 ${label} ${stamp}` }),
  })
  check(`注册 ${label} 201`, res.status === 201, { status: res.status })
  if (res.status !== 201) throw new Error(`register ${label}: ${res.status}`)
  const auth = await token(BASE, email, password)
  return { label, email, password, access: auth.access_token, client: api(BASE, auth.access_token) }
}

// ---- HTTP side ------------------------------------------------------------

async function createAgent(client, name) {
  const row = await client.post(`${U.user}/agents`, { display_name: name, type_id: 'build' })
  return row.id
}

/** One channel plus its first topic: a channel without a topic has no row. */
async function createChannel(client, name, memberIDs = [], kind = 'group') {
  const made = await client.post(`${U.workspace}/conv/channels`, { kind, name, member_ids: memberIDs })
  const id = made.channel.id
  const topic = await client.post(`${U.workspace}/conv/channels/${encodeURIComponent(id)}/threads`, { title: name })
  return { id, topic: topic.thread?.id ?? '' }
}

const listChannels = (client) =>
  client.get(`${U.workspace}/conv/channels?expand=members,topic`).then((body) => body.channels ?? [])

const isDM = (ch) =>
  ch.kind === 'private' &&
  (ch.members ?? []).length === 2 &&
  (ch.members ?? []).every((member) => member.member_kind === 'agent')

const dmTopicIDs = (channels) =>
  channels
    .filter(isDM)
    .map((ch) => ch.latest_topic?.id)
    .filter(Boolean)

async function waitForDMs(client, want, timeout = 180_000) {
  const started = Date.now()
  while (Date.now() - started < timeout) {
    const rows = dmTopicIDs(await listChannels(client))
    if (rows.length >= want) return rows
    await new Promise((resolve) => setTimeout(resolve, 5000))
  }
  return dmTopicIDs(await listChannels(client))
}

// ---- browser side ---------------------------------------------------------

async function openAccount(browser, account) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()
  await login(page, BASE, account.email, account.password)
  await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-object-section="channels"]', { timeout: 45_000 })
  await page.waitForTimeout(1200)
  return { ctx, page }
}

const CH = '[data-object-section="channels"]:visible'
const rowsIn = (page) => page.locator(`${CH} [data-object-kind="channel"], ${CH} [data-object-dm-group]`)
const group = (page) => page.locator('[data-object-dm-group]:visible').first()
// Counted, not located: a missing group must be a FAIL, not a 30s wait for an
// element that will never appear.
const groupCount = (page) => page.locator('[data-object-dm-group]:visible').count()
const dmRows = (page) => page.locator('[data-dm-row]:visible')

const rowKinds = (page) =>
  rowsIn(page).evaluateAll((els) =>
    els.map((el) => (el.hasAttribute('data-object-dm-group') ? 'group' : el.getAttribute('data-channel-row'))),
  )
const dmRowIDs = (page) =>
  dmRows(page).evaluateAll((els) => els.map((el) => el.getAttribute('data-channel-row')))
// Group chats only: a DM row is a channel row too, and comparing a folded list
// (no DM rows) with an expanded one (five more rows) would never match. The
// test is about the channel rows the group does not contain.
const groupChatIDs = (page) =>
  page
    .locator(`${CH} [data-object-kind="channel"]:not([data-dm-row])`)
    .evaluateAll((els) => els.map((el) => el.getAttribute('data-channel-row')))
const pinnedSignature = (page) =>
  page
    .locator('[data-pinned] [data-object]')
    .evaluateAll((els) =>
      els.map((el) => `${el.getAttribute('data-object-kind')}:${el.getAttribute('data-agent-row') ?? el.getAttribute('data-channel-row')}`),
    )
// Only the rows that carry a member count: a DM row has none, and the count
// belongs to the channel rows before the group either way.
const countTexts = (page) =>
  page
    .locator(`${CH} [data-object-kind="channel"] [data-object-count]`)
    .evaluateAll((els) => els.map((el) => el.textContent?.trim() ?? ''))

// The regression NFR-1 guards is "opening the group refetches the channel list or
// rewrites the pins". The page has its own 10s attention poll and a 30s session
// poll, so counting every request would fail on a timer; only these two
// addresses count, and only inside the window the click is made in.
const refetchesList = (request) => /\/(conv\/channels|agent-pins)(\?|$)/.test(request.url())
const countRefetches = (page, sink) => {
  const onRequest = (request) => {
    if (refetchesList(request)) sink.count += 1
  }
  page.on('request', onRequest)
  return () => page.off('request', onRequest)
}

const sameSet = (left, right) =>
  left.length === right.length && [...left].sort().every((value, index) => value === [...right].sort()[index])
const sameOrder = (left, right) => left.length === right.length && left.every((value, index) => value === right[index])
const pinKey = (pin) => `${pin.kind}:${pin.id}`
const samePins = (left, right) => sameOrder(left.map(pinKey), right.map(pinKey))

async function settle(page, ms = 600) {
  await page.waitForTimeout(ms)
}

const expandedOf = (page) => group(page).getAttribute('aria-expanded')

async function expandDMs(page) {
  if ((await expandedOf(page)) !== 'true') {
    await group(page).click()
    await settle(page)
  }
}

async function collapseDMs(page) {
  if ((await expandedOf(page)) === 'true') {
    await group(page).click()
    await settle(page)
  }
}

/** A DM per (from, to) pair, made through a real agent turn. */
async function makeDMs(page, client, pairs, want) {
  for (const [from, to] of pairs) {
    if (dmTopicIDs(await listChannels(client)).length >= want) break
    await openAgent(page, from)
    await sendTurn(page, `用 agent_message 工具给「${to}」发一条消息，内容：折叠验收。只做这一件事。`, {
      timeout: 180_000,
    })
  }
  const ids = await waitForDMs(client, want)
  if (ids.length < want) {
    fail(`造 ${want} 个私聊`, { want, got: ids.length, pairs })
  }
  return ids
}

// ---- the 200-row cut ------------------------------------------------------

/** 195 channels + 5 DMs: the list truncates at 200, so this is the full window. */
async function runScale(browser) {
  const account = await register('scale')
  for (let i = 1; i <= 195; i += 1) await createChannel(account.client, `规模频道 ${i}`)
  const names = ['规模助手 1', '规模助手 2', '规模助手 3']
  for (const name of names) await createAgent(account.client, name)
  const view = await openAccount(browser, account)
  const page = view.page
  try {
    const mine = await account.client.get(`${U.user}/me/agents`)
    const builtin = mine.find((row) => /NanoSec/.test(row.display_name)) ?? mine[0]
    const sender = builtin.display_name
    const dmIDs = await makeDMs(page, account.client, [
      [sender, names[0]],
      [sender, names[1]],
      [sender, names[2]],
      [names[0], names[1]],
      [names[0], names[2]],
    ], 5)

    await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded' })
    await page.waitForSelector(`${CH} [data-object-kind="channel"]`, { timeout: 45_000 })
    await settle(page, 1500)

    const collapsed = await rowsIn(page).count()
    check('TP-29 折叠 196 行', collapsed === 196, { rows: collapsed })
    const order = await groupChatIDs(page)
    const refetches = { count: 0 }
    const stopCounting = countRefetches(page, refetches)
    await expandDMs(page)
    const expanded = await rowsIn(page).count()
    const dmShown = await dmRowIDs(page)
    await collapseDMs(page)
    stopCounting()
    check('TP-29 展开 201 行', expanded === 201, { rows: expanded })
    check('TP-29 展开收起不重拉列表', refetches.count === 0, {
      refetches: refetches.count,
      dmShown: dmShown.length,
      dmIDs: dmIDs.length,
    })
    check('TP-29 群聊顺序逐项不变', sameOrder(await groupChatIDs(page), order), {
      before: order.length,
      after: (await groupChatIDs(page)).length,
    })
  } finally {
    await view.ctx.close()
  }
}

async function runFolded(browser) {
  // account A: channels only, so the group must not exist at all (AC-11)
  const solo = await register('solo')
  for (let i = 1; i <= 4; i += 1) await createChannel(solo.client, `验收频道 ${i}`)
  const soloView = await openAccount(browser, solo)
  try {
    check('TP-20 无私聊账号没有分组', (await group(soloView.page).count()) === 0, {
      group: await group(soloView.page).count(),
    })
    check('TP-20 无私聊账号 4 行', (await rowsIn(soloView.page).count()) === 4, {
      rows: await rowsIn(soloView.page).count(),
    })
  } finally {
    await soloView.ctx.close()
  }

  // account B: both kinds on one list
  const main = await register('main')
  for (let i = 1; i <= 3; i += 1) await createChannel(main.client, `折叠频道 ${i}`)
  const names = ['折叠助手 1', '折叠助手 2', '折叠助手 3']
  const agents = []
  for (const name of names) agents.push(await createAgent(main.client, name))
  const view = await openAccount(browser, main)
  const page = view.page
  try {
    check('账号 B 起步没有私聊', dmTopicIDs(await listChannels(main.client)).length === 0)

    const mine = await main.client.get(`${U.user}/me/agents`)
    const builtin = mine.find((row) => /NanoSec/.test(row.display_name)) ?? mine[0]
    const sender = builtin.display_name
    const pairs = [
      [sender, names[0]],
      [sender, names[1]],
      [sender, names[2]],
      [names[0], names[1]],
      [names[0], names[2]],
    ]
    const dmIDs = await makeDMs(page, main.client, pairs, 5)
    check('5 个私聊由真实回合造成', dmIDs.length === 5, { dmIDs })

    const home = async () => {
      await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded' })
      await page.waitForSelector(`${CH} [data-object-kind="channel"]`, { timeout: 45_000 })
      await settle(page, 1200)
    }
    await home()

    const snapshot = await main.client.get(`${U.user}/agent-pins`).then((body) => body.items ?? [])
    try {
      // TP-11 / TP-12: folded, and the group row says only its name.
      const collapsedKinds = await rowKinds(page)
      check('TP-11 折叠态 4 行且分组在最后', collapsedKinds.length === 4 && collapsedKinds[3] === 'group', {
        kinds: collapsedKinds,
      })
      check('TP-11 折叠态没有私聊行', (await dmRows(page).count()) === 0, {
        dmRows: await dmRows(page).count(),
      })

      // A missing group is a FAIL, not a wait: every check below needs it, so
      // they are skipped (with one named failure) rather than timing out.
      const hasGroup = (await groupCount(page)) === 1
      check('TP-12 分组存在', hasGroup, { groups: await groupCount(page) })
      if (hasGroup) {
        const g = group(page)
        const groupText = (await g.innerText()).trim()
        check('TP-12 分组只显示名字', groupText === '私聊', { text: groupText })
        check('TP-12 分组无计数无未读', (await g.locator('[data-object-count]').count()) === 0 && (await g.locator('[data-channel-unread]').count()) === 0, {
          count: await g.locator('[data-object-count]').count(),
          unread: await g.locator('[data-channel-unread]').count(),
        })

        const groupChatSnapshot = await groupChatIDs(page)
        const countSnapshot = await countTexts(page)

        // TP-13 / TP-14: one click opens the DMs, the next folds them back.
        await expandDMs(page)
        const expandedIDs = await dmRowIDs(page)
        check('TP-13 展开 5 个私聊、分区 9 行', expandedIDs.length === 5 && (await rowsIn(page).count()) === 9, {
          dmRows: expandedIDs.length,
          rows: await rowsIn(page).count(),
        })
        check('TP-13 展开的正是 API 侧那 5 个私聊话题', sameSet(expandedIDs, dmIDs), { expandedIDs, dmIDs })

        await collapseDMs(page)
        check('TP-14 收起回到 4 行 0 私聊', (await rowsIn(page).count()) === 4 && (await dmRows(page).count()) === 0, {
          rows: await rowsIn(page).count(),
          dmRows: await dmRows(page).count(),
        })
        check('TP-14 群聊顺序逐项不变', sameOrder(await groupChatIDs(page), groupChatSnapshot), {
          before: groupChatSnapshot,
          after: await groupChatIDs(page),
        })

        // TP-15 / TP-16 / TP-17: what a row carries.
        await expandDMs(page)
        const dmCounts = await dmRows(page).evaluateAll((els) =>
          els.map((el) => el.querySelectorAll('[data-object-count]').length),
        )
        check('TP-15 私聊行没有成员数节点', dmCounts.every((n) => n === 0), { dmCounts })
        check('TP-15 群聊成员数与展开前相同', sameOrder(await countTexts(page), countSnapshot), {
          before: countSnapshot,
          after: await countTexts(page),
        })

        const pinInDMs = await dmRows(page).evaluateAll((els) =>
          els.map((el) => el.querySelectorAll('button[aria-label]').length),
        )
        const firstDM = (await dmRows(page).first().getAttribute('data-channel-row')) ?? ''
        check('TP-16 私聊行没有置顶按钮', pinInDMs.every((n) => n === 0), { pinInDMs })
        await dmRows(page).first().locator('button').first().click()
        await settle(page, 800)
        check('TP-16 点私聊打开该会话', page.url().includes(`thread=${encodeURIComponent(firstDM)}`), {
          url: page.url(),
          firstDM,
        })

        await home()
        const urlBefore = page.url()
        const pinInGroup = await group(page).locator('button[aria-label]').count()
        check('TP-17 分组行没有置顶按钮', pinInGroup === 0, { pinInGroup })
        await group(page).click()
        await settle(page)
        check('TP-17 点分组只翻展开态、不改 URL', (await expandedOf(page)) === 'true' && page.url() === urlBefore, {
          expanded: await expandedOf(page),
          url: page.url(),
        })
        await collapseDMs(page)

        // TP-18: a pinned channel stays on top, the group stays at the foot.
        const pinTarget = groupChatSnapshot[0]
        const targetRow = page.locator(`${CH} [data-channel-row="${pinTarget}"]`)
        await targetRow.getByRole('button', { name: /置顶|Pin/ }).first().click()
        await settle(page, 1200)
        const pinnedRows = page.locator('[data-pinned] [data-object-kind="channel"]')
        check('TP-18 置顶段 1 行且是它', (await pinnedRows.count()) === 1 && (await pinnedRows.first().getAttribute('data-channel-row')) === pinTarget, {
          pinned: await pinnedRows.count(),
          pinTarget,
        })
        check('TP-18 工作项段剩 2 群聊 + 分组', (await rowsIn(page).count()) === 3, { rows: await rowsIn(page).count() })
        const orderAfterPin = await page.evaluate(() => {
          const seen = []
          for (const el of document.querySelectorAll('[data-object-kind="channel"], [data-object-dm-group]')) {
            seen.push(el.hasAttribute('data-object-dm-group') ? 'group' : el.getAttribute('data-channel-row'))
          }
          return seen
        })
        check('TP-18 DOM 顺序：置顶 → 群聊 → 分组', orderAfterPin[0] === pinTarget && orderAfterPin[orderAfterPin.length - 1] === 'group', {
          order: orderAfterPin,
        })
        await pinnedRows.first().getByRole('button', { name: /取消置顶|Unpin/ }).first().click()
        await settle(page, 1000)

        // TP-19: a pin on a DM never makes a pinned row.
        await main.client.put(`${U.user}/agent-pins`, { items: [{ kind: 'channel', id: dmIDs[0] }] })
        await page.reload({ waitUntil: 'domcontentloaded' })
        await page.waitForSelector(`${CH} [data-object-kind="channel"]`, { timeout: 45_000 })
        await settle(page, 1200)
        check('TP-19 置顶段没有私聊行', (await page.locator('[data-pinned] [data-dm-row]').count()) === 0, {
          pinnedDMs: await page.locator('[data-pinned] [data-dm-row]').count(),
        })
        check('TP-19 折叠态没有私聊行', (await dmRows(page).count()) === 0, { dmRows: await dmRows(page).count() })
        await expandDMs(page)
        const pinnedDMAppearances = (await dmRowIDs(page)).filter((id) => id === dmIDs[0]).length
        check('TP-19 展开后该私聊恰好出现一次', pinnedDMAppearances === 1, { appearances: pinnedDMAppearances })
        await main.client.put(`${U.user}/agent-pins`, { items: snapshot })

        // TP-21: a reload forgets the expansion.
        await home()
        await expandDMs(page)
        await page.reload({ waitUntil: 'domcontentloaded' })
        await page.waitForSelector(`${CH} [data-object-kind="channel"]`, { timeout: 45_000 })
        await settle(page, 1200)
        check('TP-21 刷新后回到折叠', (await dmRows(page).count()) === 0 && (await rowsIn(page).count()) === 4, {
          dmRows: await dmRows(page).count(),
          rows: await rowsIn(page).count(),
        })

        // TP-22: a panel that went away comes back folded. Two routes, because the
        // app has two: the activity-bar icon (close, then open) and the layout
        // menu's own switch after the dock header's Hide button. The design's §9.2
        // says "Hide dock, then click the icon once", but a single click only puts
        // the tab back and leaves the dock at width 0 (measured on both the old and
        // the new build), so that step would wait forever for a box that never
        // comes. AC-13 does not name a route; this follows the two that work.
        const bar22 = page.locator('[data-activity-bar] [data-plugin-id="agents"]').first()
        await expandDMs(page)
        await bar22.click()
        await settle(page, 800)
        await bar22.click()
        await settle(page, 1500)
        check('TP-22 面板关闭再打开后回到折叠', (await dmRows(page).count()) === 0 && (await expandedOf(page)) === 'false' && (await groupCount(page)) === 1, {
          dmRows: await dmRows(page).count(),
          expanded: await expandedOf(page),
          groups: await groupCount(page),
        })

        await expandDMs(page)
        await page.locator('[data-dock="left"] button[aria-label="Hide dock"]').first().click()
        await settle(page, 800)
        const layoutBtn = page.locator('[data-activity-bar] button[aria-label]:not([data-plugin-id])').last()
        await layoutBtn.click()
        await settle(page, 400)
        const leftSwitch = page.locator('[role="switch"][aria-label="左侧栏"]').first()
        const wasOff = (await leftSwitch.getAttribute('aria-checked')) === 'false'
        await leftSwitch.click()
        await settle(page, 1500)
        await page.keyboard.press('Escape')
        check('TP-22 隐藏左侧栏后从布局开关恢复并折叠', wasOff && (await dmRows(page).count()) === 0 && (await expandedOf(page)) === 'false', {
          wasOff,
          dmRows: await dmRows(page).count(),
          expanded: await expandedOf(page),
        })

        // TP-25: the click is local — fast, and it refetches nothing.
        await home()
        const refetches25 = { count: 0 }
        const stopCounting25 = countRefetches(page, refetches25)
        const elapsed = await page.evaluate(async () => {
          const button = [...document.querySelectorAll('[data-object-section="channels"] [data-object-dm-group]')]
            .find((el) => el.offsetParent !== null)
          const started = performance.now()
          button.click()
          while (button.getAttribute('aria-expanded') !== 'true') {
            await new Promise((resolve) => requestAnimationFrame(resolve))
          }
          return performance.now() - started
        })
        await settle(page, 300)
        stopCounting25()
        check('TP-25 展开 ≤300ms 且不重拉列表', elapsed <= 300 && refetches25.count === 0, { elapsed, refetches: refetches25.count })
        await collapseDMs(page)

        // TP-26: the group is a real button, for the keyboard too.
        const g26 = group(page)
        await g26.focus()
        const focused = await page.evaluate(() => document.activeElement?.hasAttribute('data-object-dm-group') ?? false)
        await page.keyboard.press('Enter')
        await settle(page, 500)
        const afterEnter = await expandedOf(page)
        await page.keyboard.press('Space')
        await settle(page, 500)
        const afterSpace = await expandedOf(page)
        const stillFocused = await page.evaluate(() => document.activeElement?.hasAttribute('data-object-dm-group') ?? false)
        check('TP-26 键盘可聚焦并切换', focused && afterEnter === 'true' && afterSpace === 'false' && stillFocused, {
          focused, afterEnter, afterSpace, stillFocused,
        })

        // TP-23 / TP-24: a private channel with a person is a channel, not a DM.
        const y = await createChannel(main.client, '两人频道 Y', [agents[0]], 'private')
        const w = await createChannel(main.client, '五人频道 W', agents, 'group')
        await home()
        await expandDMs(page)
        const yRow = page.locator(`${CH} [data-channel-row="${y.topic}"]`)
        check('TP-23 两人频道有成员数与置顶按钮', (await yRow.locator('[data-object-count]').count()) === 1 && (await yRow.locator('button[aria-label]').count()) === 1, {
          counts: await yRow.locator('[data-object-count]').count(),
          pins: await yRow.locator('button[aria-label]').count(),
        })
        const idsInOrder = await rowKinds(page)
        const yAt = idsInOrder.indexOf(y.topic)
        const wAt = idsInOrder.indexOf(w.topic)
        const groupAt = idsInOrder.lastIndexOf('group')
        check('TP-23/24 Y、W 在分组之前', yAt >= 0 && wAt >= 0 && groupAt > Math.max(yAt, wAt), { order: idsInOrder })
        check('TP-24 同屏展开的私聊只有真私聊', sameSet(await dmRowIDs(page), dmIDs), { dmRows: await dmRowIDs(page) })

        // TP-27: the same list on a phone.
        await page.setViewportSize({ width: 375, height: 812 })
        await page.reload({ waitUntil: 'domcontentloaded' })
        await settle(page, 1200)
        const bar = page.locator('[data-activity-bar] [data-plugin-id="agents"]').first()
        if (await bar.count()) await bar.click()
        await settle(page, 1000)
        const mobileRows = await rowsIn(page).count()
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
        check('TP-27 375×812 折叠 6 行且不横向溢出', mobileRows === 6 && overflow <= 0, { rows: mobileRows, overflow })
        await expandDMs(page)
        check('TP-27 展开 11 行', (await rowsIn(page).count()) === 11, { rows: await rowsIn(page).count() })
        await collapseDMs(page)
        await page.setViewportSize({ width: 1440, height: 900 })
        await page.reload({ waitUntil: 'domcontentloaded' })
        await settle(page, 1200)

        // TP-28: opening and closing neither reshuffles, scrolls, nor disturbs the
        // pinned section. A pin is set first, or "the pinned section is unchanged"
        // would compare two absences.
        const pinFor28 = groupChatSnapshot[0]
        await main.client.put(`${U.user}/agent-pins`, { items: [{ kind: 'channel', id: pinFor28 }] })
        await home()
        const scroller = page.locator(`${CH} [data-object-kind="channel"]`).first().locator('xpath=ancestor::div[contains(@class,"overflow-y-auto")][1]')
        await scroller.evaluate((el) => { el.scrollTop = 0 })
        const beforeOrder = await groupChatIDs(page)
        const beforePinned = await pinnedSignature(page)
        const beforeScroll = await scroller.evaluate((el) => el.scrollTop)
        await expandDMs(page)
        const afterExpandOrder = await groupChatIDs(page)
        await collapseDMs(page)
        const afterScroll = await scroller.evaluate((el) => el.scrollTop)
        const afterPinned = await pinnedSignature(page)
        check('TP-28 展开收起不改群聊顺序与滚动', sameOrder(beforeOrder, afterExpandOrder) && Math.abs(afterScroll - beforeScroll) <= 28, {
          beforeOrder, afterExpandOrder, beforeScroll, afterScroll,
        })
        check('TP-28 置顶段内容不变', sameOrder(beforePinned, afterPinned) && beforePinned.length === 1, {
          beforePinned, afterPinned,
        })
        await main.client.put(`${U.user}/agent-pins`, { items: snapshot })
      }
    } finally {
      await main.client.put(`${U.user}/agent-pins`, { items: snapshot })
      const restored = await main.client.get(`${U.user}/agent-pins`).then((body) => body.items ?? [])
      check('TP-30 pins 已还原为运行前快照', samePins(restored, snapshot), { restored, snapshot })
    }
  } finally {
    await view.ctx.close()
  }
}

// ---- the run --------------------------------------------------------------

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  // --scale is a run of its own: 195 channels + 5 DMs is a different account and
  // a different shape, and the folded-list scenario would only add rows and time
  // to it (design §10.1).
  if (SCALE) await runScale(browser)
  else await runFolded(browser)
} finally {
  await browser.close()
}

const failed = results.filter((row) => !row.ok)
console.log(`\n${failed.length === 0 ? 'ok  ' : 'FAIL'} dm-fold ${results.length - failed.length}/${results.length}`)
process.exit(failed.length === 0 ? 0 : 1)
