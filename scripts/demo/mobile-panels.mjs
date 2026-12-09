// The phone gate: the bottom bar is a picker, and channels are reachable.
//
//   node mobile-panels.mjs            # against dev
//   node mobile-panels.mjs --base ... --label ...
//
// Two regressions this locks down (20995ba):
//   1. the bar was filtered to the open tab set, so a panel outside the defaults
//      could not be opened at all;
//  2. closing the active panel removed its icon from the bar.
// Plus the missing entry point: channels had no panel, so the only way in was a
// hand-written ?thread= address.
//
// It registers its own account, so it never depends on demo data.
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'

const argv = process.argv.slice(2)
const arg = (name, fallback) => {
  const i = argv.findIndex((a) => a === `--${name}` || a.startsWith(`--${name}=`))
  if (i < 0) return fallback
  const raw = argv[i]
  if (raw.includes('=')) return raw.slice(raw.indexOf('=') + 1)
  return argv[i + 1] && !argv[i + 1].startsWith('--') ? argv[i + 1] : true
}

const BASE = String(arg('base', process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn')).replace(/\/$/, '')
const LABEL = String(arg('label', `mobile-${new Date().toISOString().slice(5, 16).replace(/[-:T]/g, '')}`))
const SHOTS = path.join('out', 'shots', LABEL)

const stamp = Date.now().toString(36)
const EMAIL = `mobile.${stamp}@nanosec.dev`
const PASSWORD = `Mobile-${stamp}-2026`

const results = []
const check = (name, ok, detail) => {
  results.push({ name, ok })
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}

async function register(base, email, password) {
  const res = await fetch(`${base}/api/v1/auth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email, password }),
  })
  const text = await res.text()
  if (!res.ok) throw new Error(`register ${res.status}: ${text.slice(0, 200)}`)
  return JSON.parse(text).access_token
}

const token = await register(BASE, EMAIL, PASSWORD)

// The account needs agents to put in a channel; the genesis one counts.
const api = async (method, path, body) => {
  const res = await fetch(BASE + path, {
    method,
    headers: {
      authorization: `Bearer ${token}`,
      ...(body ? { 'content-type': 'application/json' } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  return res.json()
}
const fleet = await api('GET', '/api/user/v1/me/agents')
const agents = Array.isArray(fleet) ? fleet : (fleet.agents ?? [])
for (let i = 1; i <= 5; i += 1) {
  await api('POST', '/api/user/v1/agents', { display_name: `手机验收 ${i}`, type_id: 'build' })
}

let stage = 'launch'
const browser = await chromium.launch({ args: ['--no-sandbox'] })
const ctx = await browser.newContext({
  viewport: { width: 390, height: 844 },
  deviceScaleFactor: 3,
  isMobile: true,
  hasTouch: true,
  locale: 'zh-CN',
  reducedMotion: 'reduce',
})
await ctx.addInitScript(() => {
  try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
})
const page = await ctx.newPage()

try {
  stage = 'open the login page'
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('input[type=email]', { timeout: 30_000 })
  stage = 'sign in'
  await page.fill('input[type=email]', EMAIL)
  await page.fill('input[type=password]', PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForURL(/\/agent/, { timeout: 60_000 })
  stage = 'load the workbench'
  // The plugin host occasionally paints late on a cold cache (one earlier run
  // timed out here anonymously). One reload separates "slow first paint" from
  // "the workbench is broken": a genuinely missing bar still fails.
  let ready = false
  for (let attempt = 0; attempt < 2 && !ready; attempt += 1) {
    ready = await page
      .waitForSelector('[data-plugin-id]', { timeout: 25_000 })
      .then(() => true)
      .catch(() => false)
    if (!ready) {
      await page.reload({ waitUntil: 'domcontentloaded' })
      await page.waitForTimeout(2000)
    }
  }
  if (!ready) {
    throw new Error('the workbench never rendered its bottom bar')
  }
  await page.waitForTimeout(1500)

  // ── 1. the bar lists every registered panel ────────────────────────────────
  const total = Number(await page.locator('[data-panel-total]').first().getAttribute('data-panel-total'))
  const icons = await page.locator('[data-plugin-id]').count()
  check('底栏图标数 = 控制台注册的面板数', total > 0 && icons === total, { icons, total })

  const ids = await page.locator('[data-plugin-id]').evaluateAll((els) => els.map((el) => el.getAttribute('data-plugin-id')))
  // These are outside the phone's default tab set; before the fix they had no
  // icon at all, which is what made them unreachable.
  const outsideDefaults = ['git', 'terminal', 'user-config'].filter((id) => ids.includes(id))
  check('默认集之外的面板同样在底栏', outsideDefaults.length === 3, { outsideDefaults, ids })

  const widths = await page.locator('[data-plugin-id]').evaluateAll((els) =>
    els.map((el) => Math.round(el.getBoundingClientRect().width)))
  const narrowest = Math.min(...widths)
  check('每个图标 ≥32px', narrowest >= 32, { narrowest })

  const barMetrics = await page.evaluate(() => {
    const bar = document.querySelector('[data-activity-bar="horizontal"]')
    return bar ? { scrollWidth: bar.scrollWidth, clientWidth: bar.clientWidth } : null
  })
  check('底栏自身可横向滚动', Boolean(barMetrics && barMetrics.scrollWidth > barMetrics.clientWidth), barMetrics)

  const docOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  check('页面不横向溢出', docOverflow <= 0, { docOverflow })

  // ── 2. a tap opens a closed panel; a second tap closes it but keeps its icon ─
  const git = page.locator('[data-plugin-id="git"]')
  await git.scrollIntoViewIfNeeded()
  await git.click()
  await page.waitForTimeout(1200)
  check('点未打开的面板 → 打开并激活', (await git.getAttribute('aria-pressed')) === 'true', {
    pressed: await git.getAttribute('aria-pressed'),
  })

  await git.click()
  await page.waitForTimeout(900)
  check('再点一次 → 取消激活', (await git.getAttribute('aria-pressed')) === 'false')
  check('取消激活后图标仍在底栏', (await page.locator('[data-plugin-id="git"]').count()) === 1)

  // ── 3. channels: create one from the panel ────────────────────────────────
  await page.locator('[data-plugin-id="channels"]').click()
  await page.waitForTimeout(1500)
  check('频道面板可见', (await page.locator('[data-channel-list]').count()) === 1)

  await page.locator('[data-channel-list] header button').last().click()
  await page.waitForSelector('[data-channel-create]', { timeout: 10_000 })
  await page.fill('[data-channel-create] input[placeholder]', `手机频道 ${stamp}`)
  const boxes = page.locator('[data-channel-create] input[type=checkbox]')
  const boxCount = await boxes.count()
  for (let i = 0; i < boxCount; i += 1) {
    await boxes.nth(i).check()
  }
  check('创建表单列出全部 agent', boxCount === agents.length + 5, { boxCount, agents: agents.length })
  await page.locator('[data-channel-create] button').first().click()
  await page.waitForURL(/thread=/, { timeout: 30_000 })
  await page.waitForSelector('[data-channel]', { timeout: 30_000 })
  check('创建后打开了频道', page.url().includes('thread='), { url: page.url().slice(-60) })

  // The channel is in the list too (go back to the panel and look).
  await page.locator('[data-plugin-id="channels"]').click()
  await page.waitForTimeout(1200)
  const rows = await page.locator('[data-channel-row]').count()
  check('频道出现在列表里', rows >= 1, { rows })

  // ── 4. members panel from the channel header ──────────────────────────────
  await page.locator('[data-plugin-id="chat"]').click()
  await page.waitForSelector('[data-channel]', { timeout: 15_000 })
  await page.getByRole('button', { name: /打开成员列表|Open the member list/ }).first().click()
  let panelShown = true
  try {
    await page.waitForSelector('[data-channel-members-panel]', { timeout: 15_000 })
  } catch {
    panelShown = false
  }
  const memberRows = await page.locator('[data-channel-members-panel] [data-member-row]').count()
  check('成员面板显示 7 个成员', panelShown && memberRows === 7, { panelShown, memberRows })

  fs.mkdirSync(SHOTS, { recursive: true })
  await page.screenshot({ path: path.join(SHOTS, 'members.png') })
  await page.locator('[data-plugin-id="channels"]').click()
  await page.waitForTimeout(800)
  await page.screenshot({ path: path.join(SHOTS, 'channels.png') })
  console.log(`     shots → ${SHOTS}`)

  await browser.close()
} catch (err) {
  // Name the step: "waitForSelector timed out" alone sent one round chasing the
  // wrong thing, and a screenshot of the moment is worth more than the message.
  check(`脚本中断（${stage}）— ${err.message.split('\n')[0]}`, false)
  try {
    fs.mkdirSync(SHOTS, { recursive: true })
    await page.screenshot({ path: path.join(SHOTS, 'failure.png'), fullPage: false })
    console.log(`     失败截图 → ${path.join(SHOTS, 'failure.png')}`)
    console.log(`     url=${page.url()}`)
  } catch { /* the browser may already be gone */ }
  await browser.close().catch(() => {})
}

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks ok — account ${EMAIL}, label ${LABEL}`)
if (failed.length) {
  console.log('failed:')
  for (const f of failed) console.log(`  - ${f.name}`)
  process.exit(1)
}
console.log('MOBILE OK')
