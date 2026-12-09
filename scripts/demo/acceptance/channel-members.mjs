// C 组（成员面板）的判据：每行一个状态胶囊 + 一个暂停键，暂停真的传到总线。
//
//   node scripts/demo/acceptance/channel-members.mjs
import { chromium } from 'playwright'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')
function loadDemoEnv() {
  if (process.env.DEMO_EMAIL && process.env.DEMO_PASSWORD) return
  for (const f of [process.env.DEMO_ENV, process.env.HOME && path.resolve(process.env.HOME,'tmp/pw/.env.demo'), path.resolve(here,'../../../../../tmp/pw/.env.demo')].filter(Boolean)) {
    if (!fs.existsSync(f)) continue
    for (const line of fs.readFileSync(f,'utf8').split('\n')) { const m=line.match(/^\s*([A-Z_]+)\s*=\s*(.*)\s*$/); if(m) process.env[m[1]] ??= m[2] }
    return
  }
}
loadDemoEnv()

const results = []
const check = (name, ok, detail) => { results.push({name, ok:Boolean(ok)}); console.log(`${ok?'ok  ':'FAIL'} ${name}${detail===undefined?'':` — ${JSON.stringify(detail)}`}`) }

async function token() {
  const r = await fetch(`${BASE}/api/auth/v1/token`, {method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({email:process.env.DEMO_EMAIL,password:process.env.DEMO_PASSWORD})})
  if (!r.ok) throw new Error(`login ${r.status}`)
  return (await r.json()).access_token
}
const auth = await token()
const threads = await fetch(`${BASE}/api/user/v1/threads`, {headers:{authorization:`Bearer ${auth}`}}).then(r=>r.json())
const list = Array.isArray(threads) ? threads : (threads.threads ?? [])
const target = list.find(t => (t.members ?? []).some(m => m.kind === 'agent'))
if (!target) { console.log('FAIL no channel with agent members'); process.exit(1) }

const browser = await chromium.launch({args:['--no-sandbox']})
try {
  const ctx = await browser.newContext({viewport:{width:1440,height:900},locale:'zh-CN'})
  await ctx.addInitScript(()=>{try{localStorage.setItem('nanoportal.lang','zh')}catch{}})
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`,{waitUntil:'domcontentloaded',timeout:45000})
  await page.fill('input[type=email]',process.env.DEMO_EMAIL)
  await page.fill('input[type=password]',process.env.DEMO_PASSWORD)
  await page.click('button[type=submit]')
  await page.waitForSelector('[data-object-kind="agent"]',{timeout:45000})
  await page.waitForTimeout(2000)
  await page.goto(`${BASE}/agent?thread=${encodeURIComponent(target.id)}`,{waitUntil:'domcontentloaded',timeout:45000})
  await page.waitForSelector('[data-channel-header]',{timeout:30000})
  await page.getByRole('button',{name:/打开成员列表|Open the member list/}).first().click()
  await page.waitForSelector('[data-channel-members-panel]',{timeout:20000})
  await page.waitForTimeout(1200)

  const before = await page.evaluate(() => ({
    rows: document.querySelectorAll('[data-member-state]').length,
    states: [...document.querySelectorAll('[data-member-state]')].map(e=>e.getAttribute('data-member-state')),
    pauses: document.querySelectorAll('[data-member-pause]').length,
  }))
  check('每个 agent 成员都有状态胶囊', before.rows > 0, before)
  check('状态值都在四种之内', before.states.every(s=>['paused','replying','unanswered','idle'].includes(s)), {states: before.states})
  check('每个 agent 成员都有暂停键', before.pauses === before.rows, {pauses: before.pauses, rows: before.rows})

  // Pause the first agent and check the ledger agrees.
  const firstID = await page.evaluate(() => document.querySelector('[data-member-pause]')?.closest('[data-member-row]')?.getAttribute('data-member-row'))
  await page.locator('[data-member-pause]').first().click()
  await page.waitForTimeout(1500)
  const afterPause = await page.evaluate(() => [...document.querySelectorAll('[data-member-state]')].map(e=>e.getAttribute('data-member-state')).filter(s=>s==='paused').length)
  check('点暂停后该成员是「已暂停」', afterPause >= 1, {paused: afterPause})

  const detail = await fetch(`${BASE}/api/user/v1/threads/${encodeURIComponent(target.id)}`, {headers:{authorization:`Bearer ${auth}`}}).then(r=>r.json())
  const member = (detail.members ?? []).find(m => m.id === firstID)
  check('总线记下了 paused_at', Boolean(member?.paused_at), {member: member?.id, paused_at: member?.paused_at})

  // Resume so the demo account is left as it was.
  await page.locator('[data-member-pause="on"]').first().click()
  await page.waitForTimeout(1500)
  const detail2 = await fetch(`${BASE}/api/user/v1/threads/${encodeURIComponent(target.id)}`, {headers:{authorization:`Bearer ${auth}`}}).then(r=>r.json())
  const member2 = (detail2.members ?? []).find(m => m.id === firstID)
  check('恢复后 paused_at 清空', !member2?.paused_at, {paused_at: member2?.paused_at})

  console.log(`${results.every(r=>r.ok)?'ok  ':'FAIL'} channel-members rows=${before.rows} states=${before.states.join(',')}`)
} catch (err) {
  check(`channel-members — ${err.message.split('\n')[0]}`, false)
} finally { await browser.close() }
process.exit(results.every(r=>r.ok)?0:1)
