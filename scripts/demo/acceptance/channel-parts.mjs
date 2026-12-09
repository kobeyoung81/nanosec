// B 组判据：频道里一条消息的六个部件（界面 §6）。
//
//   node scripts/demo/acceptance/channel-parts.mjs
//
// 量的是计算样式，不是截图：头像 24×24、名字存在、角色徽章 ∈ {build, plan}、
// 时间匹配 HH:MM、气泡内距 7×10、圆角 8/3、最大宽 78%；自己的消息没有头像。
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
  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(tid)}`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-author-avatar]', { timeout: 30_000 })
  await page.waitForTimeout(1500)

  // The reader's own row only exists once the reader has spoken. Post one line so
  // "no avatar on my own message" is measured on real DOM, not skipped.
  if ((await page.locator('[data-user-message]').count()) === 0) {
    const stamp = new Date().toISOString().slice(11, 19)
    await page.fill('[data-composer-input]:visible', `B 组：自己的消息 ${stamp}`)
    await page.keyboard.press('Enter')
    // The channel polls every 3s; a send shows up on the next read.
    await page.waitForTimeout(5000)
  }

  const data = await page.evaluate(() => {
    const rows = [...document.querySelectorAll('[data-message-row]')]
    const agentRow = rows.find((r) => r.querySelector('[data-author-avatar]'))
    const ownRow = rows.find((r) => r.querySelector('[data-user-message]'))
    const avatar = agentRow?.querySelector('[data-author-avatar]')
    const name = agentRow?.querySelector('[data-author-name]')
    const role = agentRow?.querySelector('[data-author-role]')
    const time = agentRow?.querySelector('[data-message-time]')
    // the painted bubble: the widest bordered/background element inside the row
    const bubbleOf = (row) => {
      if (!row) return null
      let best = null
      for (const el of row.querySelectorAll('div,span,p')) {
        const s = getComputedStyle(el)
        if (s.backgroundColor === 'rgba(0, 0, 0, 0)' && s.borderTopWidth === '0px') continue
        if (!best || el.textContent.length >= best.textContent.length) best = el
      }
      return best
    }
    const bubble = bubbleOf(agentRow)
    const bs = bubble ? getComputedStyle(bubble) : null
    const rowWidth = agentRow ? agentRow.getBoundingClientRect().width : 0
    return {
      rows: rows.length,
      avatar: avatar ? { w: Math.round(avatar.getBoundingClientRect().width), h: Math.round(avatar.getBoundingClientRect().height), text: (avatar.textContent || '').trim() } : null,
      name: name ? (name.textContent || '').trim() : null,
      role: role ? role.getAttribute('data-author-role') : null,
      time: time ? (time.textContent || '').trim() : null,
      bubble: bs ? { padding: `${bs.paddingTop} ${bs.paddingRight}`, radiusTL: bs.borderTopLeftRadius, radiusBL: bs.borderBottomLeftRadius } : null,
      bubbleRatio: bubble && rowWidth ? Number((bubble.getBoundingClientRect().width / rowWidth).toFixed(2)) : null,
      ownExists: Boolean(ownRow),
      ownAvatars: ownRow ? ownRow.querySelectorAll('[data-author-avatar]').length : -1,
      ownName: ownRow?.querySelector('[data-author-name]')?.textContent?.trim() ?? null,
    }
  })

  check('频道有消息行', data.rows > 0, { rows: data.rows })
  check('头像 24×24 且是首字母', data.avatar?.w === 24 && data.avatar?.h === 24 && (data.avatar?.text?.length ?? 0) === 1, data.avatar)
  check('名字存在', Boolean(data.name && data.name.length > 0), { name: data.name })
  check('角色徽章 ∈ {build, plan}', data.role === 'build' || data.role === 'plan', { role: data.role })
  check('时间匹配 HH:MM', /^\d{2}:\d{2}$/.test(data.time ?? ''), { time: data.time })
  check('气泡内距 7×10', data.bubble?.padding === '7px 10px', data.bubble)
  check('气泡圆角 8/3', data.bubble?.radiusTL === '8px' && data.bubble?.radiusBL === '3px', data.bubble)
  check('气泡最大宽约 78%', (data.bubbleRatio ?? 0) <= 0.80, { ratio: data.bubbleRatio })
  check('自己的消息没有头像', data.ownAvatars === 0, { ownExists: data.ownExists, ownAvatars: data.ownAvatars })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} channel-parts avatar=${data.avatar?.w} name=${JSON.stringify(data.name)} role=${data.role} time=${data.time} padding=${data.bubble?.padding}`,
  )
} catch (err) {
  check(`channel-parts — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
