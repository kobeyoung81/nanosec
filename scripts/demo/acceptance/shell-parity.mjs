// A 组判据：单聊与频道必须是同一套防火墙——同一个输入框、同一个工具栏层。
//
//   node scripts/demo/acceptance/shell-parity.mjs
//
// 它不比较截图，比较的是 getComputedStyle：两处 [data-composer-input] 的
// padding / height / borderRadius / fontSize 必须逐项相等，两处
// [data-composer-toolbar] 的高度必须相等。页面结构不同时，这些数值会立刻分开。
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

const measure = (page) =>
  page.evaluate(() => {
    const visible = (sel) =>
      [...document.querySelectorAll(sel)].find((el) => {
        const r = el.getBoundingClientRect()
        return r.width > 20 && r.height > 10
      }) ?? null
    const input = visible('[data-composer-input]')
    const toolbar = visible('[data-composer-toolbar]')
    const styleOf = (el, keys) => (el ? Object.fromEntries(keys.map((k) => [k, getComputedStyle(el)[k]])) : null)
    return {
      input: styleOf(input, ['padding', 'height', 'borderTopLeftRadius', 'fontSize']),
      toolbarHeight: toolbar ? Math.round(toolbar.getBoundingClientRect().height) : null,
      channelPanel: document.querySelectorAll('[data-plugin-id="channel"]').length,
      channelBack: document.querySelectorAll('[data-channel-back]').length,
      // visibility, not height: a pane kept mounted behind the channel still has
      // a box, and "visible" has to mean the reader can see it.
      transcripts: [...document.querySelectorAll('[data-transcript]')].filter(
        (e) => e.getBoundingClientRect().height > 40 && getComputedStyle(e).visibility !== 'hidden',
      ).length,
    }
  })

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

  // 单聊：点智能体默认是新会话（空会话没有 transcript），所以再打开它最新的
  // 一条已有会话，量的才是“有内容的对话壳”。
  await page.locator('[data-object-kind="agent"]').first().click()
  await page.waitForSelector('[data-composer-input]:visible', { timeout: 30_000 })
  await page.waitForTimeout(1200)
  const expand = page.locator('[data-agent-expand]').first()
  if (await expand.count()) {
    await expand.click()
    await page.waitForTimeout(1200)
    const newest = page.locator('[data-inline-session]').first()
    if (await newest.count()) {
      await newest.click()
      await page.waitForTimeout(2500)
    }
  }
  const chat = await measure(page)

  // 频道：从侧栏行拿 thread id，直接导航。
  const tid = await page.locator('[data-channel-row]').first().getAttribute('data-channel-row').catch(() => null)
  if (!tid) throw new Error('no channel row in the sidebar')
  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(tid)}`, { waitUntil: 'domcontentloaded', timeout: 45_000 })
  await page.waitForSelector('[data-composer-input]:visible', { timeout: 30_000 })
  await page.waitForTimeout(2500)
  const channel = await measure(page)

  check('两处 [data-composer-input] 都存在', Boolean(chat.input && channel.input), { chat: chat.input, channel: channel.input })
  const keys = ['padding', 'height', 'borderTopLeftRadius', 'fontSize']
  const diff = keys.filter((k) => chat.input?.[k] !== channel.input?.[k])
  check(
    '输入框四项样式完全相等',
    diff.length === 0,
    Object.fromEntries(keys.map((k) => [k, [chat.input?.[k], channel.input?.[k]]])),
  )
  check('两处 [data-composer-toolbar] 高度相等', chat.toolbarHeight === channel.toolbarHeight && chat.toolbarHeight !== null,
    { chat: chat.toolbarHeight, channel: channel.toolbarHeight })
  // 打开一条已有会话后，对话面板与群聊面板各自恰好一个可见 transcript：两块面板
  // 同时挂着，任何时刻只有一个在屏上。
  check('可见 transcript 恒为 1（对话 / 群聊各一次）', chat.transcripts === 1 && channel.transcripts === 1,
    { chat: chat.transcripts, channel: channel.transcripts })
  check('群聊是独立面板（不是会话里的伪标签）', channel.channelPanel >= 1, { panel: channel.channelPanel })
  check('频道没有 [data-channel-back]', channel.channelBack === 0, { channelBack: channel.channelBack })

  console.log(
    `${results.every((r) => r.ok) ? 'ok  ' : 'FAIL'} shell-parity padding=${channel.input?.padding} height=${channel.input?.height} toolbar=${channel.toolbarHeight} panel=${channel.channelPanel} back=${channel.channelBack}`,
  )
} catch (err) {
  check(`shell-parity — ${err.message.split('\n')[0]}`, false)
} finally {
  await browser.close()
}

process.exit(results.every((r) => r.ok) ? 0 : 1)
