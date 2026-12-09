// The plan card in the transcript (2026-12-01): one clipboard icon, not two,
// and a collapsed row that sits in the conversation's rhythm.
//
//   node scripts/demo/acceptance/plan-card.mjs
//
// Judgements:
//   1. the status capsule carries exactly one clipboard glyph, and no 📋 emoji
//      anywhere on the page;
//   2. the collapsed plan card is one row: height ≤ 36px, title 14px (the
//      conversation's own size);
//   3. the plan body appears only after 展开计划.
//
// This one writes: it asks the demo account's built-in agent, in plan mode, for
// a three-step plan — one turn and one small plan file per run. A plan written
// earlier usually lives in a window the pane no longer renders, so the card only
// reliably exists for a plan this conversation just wrote.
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

const PLAN_PROMPT =
  '请用 plan_write 写一个三步计划并保存：1) 读 README；2) 跑一次构建；3) 提交。不要执行计划。'

const browser = await chromium.launch({ args: ['--no-sandbox'] })
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  await ctx.addInitScript(() => {
    try { localStorage.setItem('nanoportal.lang', 'zh') } catch { /* private mode */ }
  })
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.fill('input[type=email]', process.env.DEMO_EMAIL)
  await page.fill('input[type=password]', process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForSelector('[data-agent-select]', { timeout: 45_000 })
  await page.waitForTimeout(2000)

  // A new conversation with the built-in agent, in plan mode.
  await page.locator('[data-agent-select]').first().click()
  const composer = page.locator('[data-composer-input]:visible').first()
  await composer.waitFor({ timeout: 30_000 })
  const planMode = page.getByRole('button', { name: /^规划$|^Plan$/ }).first()
  await planMode.click()
  await page.waitForTimeout(400)
  check('切到规划模式', (await planMode.getAttribute('aria-pressed')) === 'true')

  await composer.fill(PLAN_PROMPT)
  await page.keyboard.press('Enter')
  for (let i = 0; i < 50 && (await page.locator('[data-goal-plan-card]').count()) === 0; i += 1) {
    await page.waitForTimeout(3000)
  }

  const measure = () =>
    page.evaluate(() => {
      const card = document.querySelector('[data-goal-plan-card]')
      const capsule = document.querySelector('[data-goal-capsule]')
      if (!card) return null
      const box = card.getBoundingClientRect()
      const title = card.querySelector('span.font-medium')
      return {
        height: Math.round(box.height),
        titleSize: title ? getComputedStyle(title).fontSize : null,
        open: card.hasAttribute('data-goal-plan-open'),
        md: document.querySelectorAll('[data-goal-plan-md]').length,
        clips: capsule ? capsule.querySelectorAll('svg.lucide-clipboard-list').length : 0,
        emoji: /📋/.test(document.body.innerText),
      }
    })

  const collapsed = await measure()
  if (!collapsed) throw new Error('no plan card after the turn (did the agent skip plan_write?)')
  check('折叠态卡片 ≤ 36px', collapsed.height <= 36, { height: collapsed.height })
  check('标题字号 = 14px（与正文一致）', collapsed.titleSize === '14px', { titleSize: collapsed.titleSize })
  check('折叠态没有计划正文', collapsed.md === 0, { md: collapsed.md })
  check('胶囊里恰好一个剪贴板图标', collapsed.clips === 1, { clips: collapsed.clips })
  check('页面上不再出现 📋', !collapsed.emoji)

  await page.locator('[data-goal-plan-toggle]').first().click()
  await page.waitForTimeout(1200)
  const expanded = await measure()
  check('展开后出现计划正文', expanded.md === 1, { md: expanded.md })
  check('展开后卡片变高', expanded.height > collapsed.height, {
    collapsed: collapsed.height,
    expanded: expanded.height,
  })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} plan-card collapsed=${collapsed.height}px title=${collapsed.titleSize} expanded=${expanded.height}px`,
  )
} catch (err) {
  check(`plan-card — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
