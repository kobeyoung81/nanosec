// C 组（占位收敛 + 群头进度）的判据。
//
//   node scripts/demo/acceptance/channel-round.mjs
//
// 它把界面上数到的东西与总线上的账本对齐：一个成员只有"回了""选了沉默"才
// 算结束，剩下的才是占位。群头的胶囊必须显示「本轮 x / y」，被点名却没回时转警告色。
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

async function token() {
  const res = await fetch(`${BASE}/api/auth/v1/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email: process.env.DEMO_EMAIL, password: process.env.DEMO_PASSWORD }),
  })
  if (!res.ok) throw new Error(`login ${res.status}`)
  return (await res.json()).access_token
}

const auth = await token()

/** The same rule the UI applies, computed from the ledger. */
function expectRound(thread) {
  const messages = thread.messages ?? []
  let last = null
  for (const m of messages) {
    if (m.author_kind === 'user' && (!last || m.seq > last.seq)) last = m
  }
  if (!last) return { total: 0, pending: 0, unanswered: 0 }
  const answered = new Set(
    messages.filter((m) => m.author_kind === 'agent' && m.seq > last.seq).map((m) => m.author_id),
  )
  for (const id of last.silent_by ?? []) answered.add(id)
  const delivered = last.delivered_to ?? []
  return {
    total: delivered.length,
    pending: delivered.filter((id) => !answered.has(id)).length,
    unanswered: (last.unanswered ?? []).length,
  }
}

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
  await page.waitForSelector('[data-object-kind="agent"]', { timeout: 45_000 })
  await page.waitForTimeout(2000)
  const tid = await page.locator('[data-channel-row]').first().getAttribute('data-channel-row').catch(() => null)
  if (!tid) throw new Error('no channel row in the sidebar')
  const thread = await fetch(`${BASE}/api/user/v1/threads/${encodeURIComponent(tid)}`, {
    headers: { authorization: `Bearer ${auth}` },
  }).then((r) => r.json())
  const want = expectRound(thread)

  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(tid)}`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-channel-header]', { timeout: 30_000 })
  await page.waitForTimeout(2500)

  const dom = await page.evaluate(() => {
    const progress = document.querySelector('[data-round-progress]')
    return {
      progressText: progress?.textContent?.trim() ?? null,
      warn: progress?.getAttribute('data-warn') ?? null,
      replying: document.querySelectorAll('[data-replying]').length,
      unanswered: document.querySelectorAll('[data-unanswered]').length,
    }
  })

  check('群头有「本轮 x / y」', /本轮\s*\d+\s*\/\s*\d+/.test(dom.progressText ?? ''), { text: dom.progressText })
  check('占位数 = 账本算出的未结束成员数', dom.replying === want.pending, { dom: dom.replying, want: want.pending })
  check('警告色与未应答一致', (dom.warn === '1') === want.unanswered > 0, { warn: dom.warn, unanswered: want.unanswered })
  check('沉默不产生消息行', !(thread.messages ?? []).some((m) => (m.silent_by ?? []).length > 0 && m.author_kind === 'agent' && m.content === ''), { rows: (thread.messages ?? []).length })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} channel-round progress=${JSON.stringify(dom.progressText)} pending=${dom.replying}/${want.pending} warn=${dom.warn}`,
  )
} catch (err) {
  check(`channel-round — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
