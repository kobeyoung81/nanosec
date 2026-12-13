// Acceptance: a hidden dock comes back on one icon click.
//
//   node scripts/demo/acceptance/dock-restore.mjs
//   DEMO_EMAIL=... DEMO_PASSWORD=... node scripts/demo/acceptance/dock-restore.mjs
//
// D-0…D-16 follow design §10.3. One account, the real dev portal, 1440×900
// zh-CN. With DEMO_EMAIL/DEMO_PASSWORD (or tmp/pw/.env.demo) it drives that
// account; otherwise it registers its own. The clock starts when the click is
// dispatched and stops at the first animation frame where the dock has a box.
import { execSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

import { api, token } from '../lib/api.mjs'
import { login } from '../lib/browser.mjs'

const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
const HERE = path.dirname(fileURLToPath(import.meta.url))
const OUT = process.env.OUT_DIR || path.resolve(HERE, '../../../../../uat/dock-e2e/logs')
fs.mkdirSync(OUT, { recursive: true })

function loadDemoEnv() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) return
  for (const file of [
    process.env.DEMO_ENV,
    path.resolve(HERE, '../../../../../tmp/pw/.env.demo'),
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
  results.push({ name, ok: Boolean(condition), detail })
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${name}${detail === undefined ? '' : ` — ${JSON.stringify(detail)}`}`)
}
const settle = (page, ms) => page.waitForTimeout(ms)

async function account() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) {
    const auth = await token(BASE, process.env.DEMO_EMAIL, process.env.DEMO_PASSWORD)
    return { email: process.env.DEMO_EMAIL, password: process.env.DEMO_PASSWORD, auth }
  }
  const stamp = Date.now().toString(36) + Math.random().toString(36).slice(2, 6)
  const email = `accept.dockrestore.${stamp}@nanosec.dev`
  const password = `Accept-${stamp}-2026`
  const res = await fetch(`${BASE}/api/v1/auth/register`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email, password, display_name: `dock 验收 ${stamp}` }),
  })
  if (res.status !== 201) throw new Error(`register: ${res.status} ${await res.text()}`)
  const auth = await token(BASE, email, password)
  return { email, password, auth }
}

const RIGHT = '[data-dock="right"]'
const filesIcon = (page) => page.locator('[data-activity-bar] [data-plugin-id="files"]').first()
const gitIcon = (page) => page.locator('[data-activity-bar] [data-plugin-id="git"]').first()
const dockCount = (page) => page.locator(RIGHT).count()
const dockWidth = (page) => page.evaluate(() => {
  const el = document.querySelector('[data-dock="right"]')
  return el ? el.getBoundingClientRect().width : 0
})
const tabTitles = (page) => page.evaluate(() => {
  const el = document.querySelector('[data-dock="right"]')
  if (!el) return []
  return [...el.querySelectorAll('[data-tab-index]')].map((t) => (t.innerText || '').trim())
})
const activeTitle = (page) => page.evaluate(() => {
  const el = document.querySelector('[data-dock="right"]')
  if (!el) return ''
  const tabs = [...el.querySelectorAll('[data-tab-index]')]
  const active = tabs.find((t) => t.className.includes('border-primary')) ?? tabs[0]
  return (active?.innerText || '').trim()
})
const layoutKey = (page) => page.evaluate(() => Object.keys({ ...localStorage }).find((k) => k.endsWith('.layout')))
const readLayout = async (page) => {
  const key = await layoutKey(page)
  return key ? page.evaluate((k) => JSON.parse(localStorage.getItem(k) || 'null'), key) : null
}
const openPanels = async (page) => {
  const open = page.locator('[data-activity-bar] button[aria-label="面板"], [data-activity-bar] button[aria-label="Panels"]').first()
  if (await open.count()) await open.click()
  return page.locator('[role="switch"][aria-label="右侧栏"], [role="switch"][aria-label="Right"]').first()
}
const hideDock = async (page) => {
  const btn = page.locator(`${RIGHT} button[aria-label="Hide dock"]`).first()
  if (await btn.count()) await btn.click()
  await settle(page, 350)
}
const clickOnce = async (page, icon) => {
  await icon.click()
  await settle(page, 500)
}
const widthAfterClick = async (page, icon) => {
  const started = Date.now()
  await icon.click()
  await page.evaluate(() => new Promise((done) => {
    const tick = () => {
      const el = document.querySelector('[data-dock="right"]')
      if (el && el.getBoundingClientRect().width > 0) done()
      else requestAnimationFrame(tick)
    }
    requestAnimationFrame(tick)
  }))
  return Date.now() - started
}
const p95 = (values) => {
  const sorted = [...values].sort((a, b) => a - b)
  return sorted[Math.ceil(sorted.length * 0.95) - 1] ?? null
}

const acc = await account()
const browser = await chromium.launch({ headless: true })
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
const page = await ctx.newPage()
const pageErrors = []
page.on('pageerror', (err) => pageErrors.push(String(err)))
await login(page, BASE, acc.email, acc.password)
await page.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
await page.waitForSelector('[data-activity-bar]', { timeout: 45_000 })

// Fixture: a known starting layout (files in the right dock, zh-CN). Written
// once, not on every navigation, so AC-4 can still observe a reload.
const DEFAULT_LAYOUT = {
  v: 1,
  slots: {
    left: { tabs: ['agents'], active: 'agents' },
    center: { tabs: ['chat', 'channel', 'business.tasks'], active: 'chat' },
    right: { tabs: ['files'], active: 'files' },
    bottom: { tabs: [], active: null },
  },
  sizes: { leftPct: 18, rightPct: 26, bottomPct: 34 },
  lastSlot: {},
  hiddenSlots: {},
}
await page.evaluate((seed) => {
  localStorage.setItem('nanoportal.lang', 'zh')
  const key = Object.keys({ ...localStorage }).find((k) => k.endsWith('.layout')) || 'nanosec.portal.layout'
  localStorage.setItem(key, JSON.stringify(seed))
}, DEFAULT_LAYOUT)
await page.reload({ waitUntil: 'domcontentloaded' })
await page.waitForSelector('[data-activity-bar]', { timeout: 45_000 })
await settle(page, 1500)
await page.screenshot({ path: path.join(OUT, 'dock-visible.png') })

// D-0: baseline, printed, never a failure.
try {
  const health = await (await fetch(`${BASE}/healthz`)).json()
  let head = 'unknown'
  try { head = execSync('git rev-parse --short HEAD', { encoding: 'utf8' }).trim() } catch { /* not a checkout */ }
  console.log(`info D-0 基线 — healthz=${health.version} local=${head}`)
  check('D-0 基线', true, { healthz: health.version, local: head })
} catch (err) {
  // A transient /healthz failure is information, not a verdict (design §9).
  console.log(`info D-0 基线 — healthz unreadable: ${String(err).slice(0, 120)}`)
  check('D-0 基线', true, { healthz: 'unreadable' })
}

// D-1: right dock starts on files; git lives in the activity bar, not in a tab.
{
  const title = await activeTitle(page)
  const titles = await tabTitles(page)
  check('D-1 夹具', (await dockCount(page)) > 0 && /文件|Files/i.test(title) && (await gitIcon(page).count()) > 0 && !titles.some((t) => /git|版本/i.test(t)), { title, titles })
}

// D-2: hide from the dock header, then one click on files.
{
  const before = await dockWidth(page)
  await hideDock(page)
  const hidden = await dockCount(page)
  await page.screenshot({ path: path.join(OUT, 'dock-hidden.png') })
  await clickOnce(page, filesIcon(page))
  const after = await dockWidth(page)
  await page.screenshot({ path: path.join(OUT, 'dock-restored.png') })
  check('D-2 AC-1 隐藏→点一次恢复', hidden === 0 && after > 0 && /文件|Files/i.test(await activeTitle(page)), { before, hidden, after, title: await activeTitle(page) })
}

// D-3: hide from the layout menu's right switch, then one click on files.
{
  const sw = await openPanels(page)
  if (await sw.count()) {
    await sw.click()
    await settle(page, 400)
    await page.keyboard.press('Escape').catch(() => {})
    await settle(page, 300)
    const hidden = await dockCount(page)
    await clickOnce(page, filesIcon(page))
    check('D-3 AC-2 布局开关关→点一次恢复', hidden === 0 && (await dockWidth(page)) > 0 && /文件|Files/i.test(await activeTitle(page)), { hidden })
  } else {
    check('D-3 AC-2 布局开关关→点一次恢复', false, 'no right switch')
  }
}

// D-4: a panel that is in the activity bar but not in the dock (git).
{
  await hideDock(page)
  await clickOnce(page, gitIcon(page))
  const title = await activeTitle(page)
  check('D-4 AC-3 非默认面板 git', (await dockWidth(page)) > 0 && /git|版本/i.test(title), { title })
}

// D-5: a reload keeps the dock hidden; one click restores it.
{
  await hideDock(page)
  await page.reload({ waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-activity-bar]', { timeout: 45_000 })
  await settle(page, 1200)
  const hidden = await dockCount(page)
  await clickOnce(page, filesIcon(page))
  check('D-5 AC-4 刷新后仍隐藏，点一次恢复', hidden === 0 && (await dockWidth(page)) > 0 && /文件|Files/i.test(await activeTitle(page)), { hidden })
}

// D-6: the width and the stored percentage survive the hide/show.
{
  const width = await dockWidth(page)
  const before = await readLayout(page)
  const beforePct = before?.sizes?.rightPct
  await hideDock(page)
  await clickOnce(page, filesIcon(page))
  const after = await dockWidth(page)
  const stored = await readLayout(page)
  check('D-6 AC-5 宽度与 sizes 保持', Math.abs(after - width) <= 1 && stored?.sizes?.rightPct === beforePct && beforePct === DEFAULT_LAYOUT.sizes.rightPct, { width, after, beforePct, afterPct: stored?.sizes?.rightPct })
}

// D-7: the restored panel has content, not an empty shell.
{
  await hideDock(page)
  await clickOnce(page, filesIcon(page))
  const content = await page.evaluate(() => {
    const el = document.querySelector('[data-dock="right"]')
    if (!el) return 0
    return [...el.querySelectorAll('*')].filter((n) => n.getBoundingClientRect().width > 0 && (n.textContent || '').trim()).length
  })
  check('D-7 AC-6 恢复后有内容', content > 0 && /文件|Files/i.test(await activeTitle(page)), { content, title: await activeTitle(page) })
}

// D-8: files and git restore independently.
{
  await hideDock(page)
  await clickOnce(page, filesIcon(page))
  const filesTitle = await activeTitle(page)
  await hideDock(page)
  await clickOnce(page, gitIcon(page))
  const gitTitle = await activeTitle(page)
  check('D-8 AC-7 两个面板互不串', /文件|Files/i.test(filesTitle) && /git|版本/i.test(gitTitle), { filesTitle, gitTitle })
}

// D-9: three rounds through each entry, same panel, no drift.
{
  await hideDock(page)
  await clickOnce(page, filesIcon(page))
  const width0 = await dockWidth(page)
  const rounds = []
  for (const entry of ['dock-header', 'layout-switch']) {
    for (let i = 0; i < 3; i += 1) {
      if (entry === 'dock-header') {
        await hideDock(page)
      } else {
        const sw = await openPanels(page)
        await sw.click()
        await settle(page, 300)
        await page.keyboard.press('Escape').catch(() => {})
        await settle(page, 300)
      }
      const hidden = await dockCount(page)
      await clickOnce(page, filesIcon(page))
      const sw = await openPanels(page)
      const checked = await sw.getAttribute('aria-checked').catch(() => null)
      const disabled = await sw.getAttribute('disabled').catch(() => null)
      await page.keyboard.press('Escape').catch(() => {})
      rounds.push({ entry, i, hidden, width: await dockWidth(page), active: await activeTitle(page), checked, disabled })
    }
  }
  const ok = rounds.every((r) => r.hidden === 0 && Math.abs(r.width - width0) <= 1 && /文件|Files/i.test(r.active) && r.checked === 'true' && r.disabled === null)
  check('D-9 AC-8 双入口各 3 轮', ok, { width0, rounds })
}

// D-10: clicking the active plugin hides it (guard rail), a second click returns it.
{
  await hideDock(page)
  await clickOnce(page, filesIcon(page))
  await clickOnce(page, filesIcon(page))
  const hidden = await dockCount(page)
  const sw = await openPanels(page)
  const checked = await sw.getAttribute('aria-checked').catch(() => null)
  const disabled = await sw.getAttribute('disabled').catch(() => null)
  await page.keyboard.press('Escape').catch(() => {})
  await clickOnce(page, filesIcon(page))
  check('D-10 AC-9 活动面板再点隐藏、再点恢复', hidden === 0 && checked === 'true' && disabled !== null && (await dockWidth(page)) > 0, { hidden, checked, disabled })
}

// D-11: the centre column does not move or overlap.
{
  const before = await page.evaluate(() => {
    const el = document.querySelector('[data-dock="center"]')
    return el ? { w: el.getBoundingClientRect().width, l: el.getBoundingClientRect().left } : null
  })
  await hideDock(page)
  await clickOnce(page, filesIcon(page))
  const after = await page.evaluate(() => {
    const el = document.querySelector('[data-dock="center"]')
    return el ? { w: el.getBoundingClientRect().width, l: el.getBoundingClientRect().left } : null
  })
  const noOverflow = await page.evaluate(() => document.scrollingElement.scrollWidth <= document.scrollingElement.clientWidth)
  const overlap = await page.evaluate(() => {
    const a = document.querySelector('[data-dock="right"]')?.getBoundingClientRect()
    const b = document.querySelector('[data-dock="center"]')?.getBoundingClientRect()
    if (!a || !b) return 'missing'
    return a.left < b.right - 1 ? 'overlap' : 'ok'
  })
  check('D-11 AC-10 中心列不动、无横向溢出', before && after && Math.abs(after.w - before.w) <= 1 && Math.abs(after.l - before.l) <= 1 && noOverflow && overlap === 'ok', { before, after, noOverflow, overlap })
}

// D-12: no "click again" / "restored" hint appears after the restore.
{
  await hideDock(page)
  const toastsBefore = await page.locator('[data-toast], [role="status"], [role="alert"]').count()
  await clickOnce(page, filesIcon(page))
  const text = await page.evaluate(() => document.body.innerText)
  await settle(page, 1500)
  const text2 = await page.evaluate(() => document.body.innerText)
  const toastsAfter = await page.locator('[data-toast], [role="status"], [role="alert"]').count()
  const bad = /再点一次|已恢复|click again|restored/i.test(`${text}\n${text2}`)
  check('D-12 AC-11 无「再点一次」提示', !bad && toastsAfter <= toastsBefore, { bad, toastsBefore, toastsAfter })
}

// D-13: P95 of hide→visible, 20 rounds through each entry.
{
  const perEntry = {}
  for (const entry of ['dock-header', 'layout-switch']) {
    const times = []
    for (let i = 0; i < 20; i += 1) {
      if (entry === 'dock-header') {
        await hideDock(page)
      } else {
        const sw = await openPanels(page)
        await sw.click()
        await settle(page, 250)
        await page.keyboard.press('Escape').catch(() => {})
        await settle(page, 250)
      }
      times.push(await widthAfterClick(page, filesIcon(page)))
    }
    perEntry[entry] = { p95: p95(times), min: Math.min(...times), max: Math.max(...times), n: times.length, times }
  }
  check('D-13 NFR-1 P95 ≤100ms', perEntry['dock-header'].p95 <= 100 && perEntry['layout-switch'].p95 <= 100, perEntry)
}

// D-14: the one-click route adds no endpoint the switch route does not; a
// no-restore window shows the same poll traffic (PO ruling §1, forward form).
{
  const POLL = '/api/v1/workspace/conv/'
  const capture = async (action, { before = 5000, after = 5000 } = {}) => {
    const seen = []
    const listener = (req) => {
      if (!req.url().includes('/api/')) return
      try { seen.push({ at: Date.now(), url: new URL(req.url()).pathname }) } catch { /* ignore */ }
    }
    page.on('request', listener)
    await settle(page, before)
    const at = Date.now()
    if (action) await action()
    await settle(page, after)
    page.off('request', listener)
    const inWindow = seen.map((r) => ({ ...r, side: r.at < at ? 'before' : 'after' }))
    return { all: inWindow.map((r) => r.url), poll: inWindow.filter((r) => r.url.startsWith(POLL)), other: inWindow.filter((r) => !r.url.startsWith(POLL)) }
  }
  await hideDock(page)
  const viaSwitch = await capture(async () => {
    const sw = await openPanels(page)
    await sw.click()
    await page.keyboard.press('Escape').catch(() => {})
  })
  await hideDock(page)
  const viaClick = await capture(async () => { await clickOnce(page, filesIcon(page)) })
  const control = await capture(null)
  const setOf = (r) => [...new Set(r.other.map((x) => x.url))].sort()
  const subset = setOf(viaClick).every((u) => setOf(viaSwitch).includes(u))
  const ok = setOf(viaClick).length === 0 && subset && viaClick.other.length <= viaSwitch.other.length && control.other.length === 0
  check('D-14 NFR-2 一次恢复不多发请求', ok, {
    switchOther: setOf(viaSwitch), clickOther: setOf(viaClick), controlOther: setOf(control),
    poll: { switch: viaSwitch.poll.length, click: viaClick.poll.length, control: control.poll.length },
  })
}

// D-15: phone width — chat opens and closes on one click, no dock, no overflow.
{
  const narrow = await browser.newContext({ viewport: { width: 375, height: 812 }, locale: 'zh-CN' })
  const phone = await narrow.newPage()
  await login(phone, BASE, acc.email, acc.password)
  await phone.goto(`${BASE}/agent`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await phone.waitForSelector('[data-activity-bar]', { timeout: 45_000 })
  await settle(phone, 1200)
  const chat = phone.locator('[data-activity-bar] [data-plugin-id="chat"]').first()
  const composer = () => phone.locator('textarea:visible').count()
  const before = await composer()
  await chat.click(); await settle(phone, 600)
  const closed = (await composer()) === 0
  const closedOnce = await phone.locator('[data-dock="right"]').count()
  await chat.click(); await settle(phone, 700)
  const openedAgain = (await composer()) > 0
  const overflow = await phone.evaluate(() => document.scrollingElement.scrollWidth <= window.innerWidth)
  const dockOnPhone = await phone.locator('[data-dock]').count()
  await phone.screenshot({ path: path.join(OUT, 'dock-phone.png') })
  check('D-15 NFR-3 手机 375×812', before > 0 && closed && openedAgain && closedOnce === 0 && overflow && dockOnPhone === 0, { before, closed, openedAgain, closedOnce, overflow, dockOnPhone })
  await narrow.close()
}

// D-16: the activity-bar icon keeps its pressed state and stays unnamed.
{
  const before = await filesIcon(page).getAttribute('aria-pressed')
  await hideDock(page)
  const after = await filesIcon(page).getAttribute('aria-pressed')
  const label = await filesIcon(page).getAttribute('aria-label')
  const hideButton = await page.locator('[aria-label="Hide dock"]').count()
  const title = await filesIcon(page).getAttribute('title')
  check('D-16 NFR-4 图标状态不变', before === 'true' && after === 'true' && label === null && title === null && hideButton > 0, { before, after, label, title, hideButton })
}

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks passed`)
fs.writeFileSync(path.join(OUT, 'dock-restore.json'), JSON.stringify({ base: BASE, at: new Date().toISOString(), account: acc.email, results, pageErrors }, null, 2))
await browser.close()
if (failed.length || pageErrors.length) {
  console.error(`${failed.map((r) => r.name).join(', ')}${pageErrors.length ? ` | pageErrors: ${pageErrors.join(' | ')}` : ''}`)
  process.exitCode = 1
}
