// Lists the throwaway accounts the acceptance runs created, and removes them only
// when asked twice.
//
//   node scripts/demo/acceptance/cleanup.mjs            # dry run: print what it found
//   node scripts/demo/acceptance/cleanup.mjs --apply --confirm 10
//
// Every run of accept.mjs / new-account.mjs registers a fresh account and asks for
// its agents, so a day of acceptance leaves accounts nobody owns. They are safe to
// delete — they hold no data anyone reads — but deleting a user is irreversible, so
// this tool never guesses: it prints the list first, and --apply needs the count it
// printed (--confirm) so a stale list cannot remove more than the reader saw.
//
// What counts as disposable: the display name new-account.mjs writes ("验收 …") or
// an empty one, and no activity for the last hour. demo accounts and anything with
// a real name are never touched.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const BASE = (process.env.DEMO_BASE_URL || 'https://devnanosec.kobeyoung81.cn').replace(/\/$/, '')

const argv = process.argv.slice(2)
const arg = (name) => {
  const i = argv.findIndex((a) => a === `--${name}` || a.startsWith(`--${name}=`))
  if (i < 0) return undefined
  const raw = argv[i]
  return raw.includes('=') ? raw.slice(raw.indexOf('=') + 1) : (argv[i + 1] ?? true)
}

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

const IDLE_MS = 60 * 60 * 1000

async function token() {
  const res = await fetch(`${BASE}/api/auth/v1/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email: process.env.DEMO_EMAIL, password: process.env.DEMO_PASSWORD }),
  })
  if (!res.ok) throw new Error(`login ${res.status}`)
  return (await res.json()).access_token
}

const auth = (t) => ({ authorization: `Bearer ${t}` })

const accessToken = await token()
const users = await fetch(`${BASE}/api/admin/v1/users`, { headers: auth(accessToken) }).then((r) => r.json())

const now = Date.now()
const candidates = []
for (const user of users) {
  const name = String(user.display_name ?? '')
  const disposable = name === '' || name.startsWith('验收 ')
  if (!disposable) continue
  const seen = Date.parse(user.last_activity_at ?? '')
  if (Number.isFinite(seen) && now - seen < IDLE_MS) continue
  candidates.push(user)
}

console.log(`accounts total=${users.length} disposable=${candidates.length}`)
for (const user of candidates) {
  const detail = await fetch(`${BASE}/api/admin/v1/users/${user.user_id}`, { headers: auth(accessToken) }).then((r) =>
    r.json(),
  )
  const containers = (detail.containers ?? []).map((c) => `${c.status}:${c.id.slice(0, 8)}`)
  console.log(
    `  ${user.user_id}  name=${JSON.stringify(user.display_name ?? '')}  last=${user.last_activity_at ?? '-'}  containers=[${containers.join(' ')}]`,
  )
}

if (arg('apply') !== true) {
  console.log('\ndry run: nothing removed. Re-run with --apply --confirm <count> to remove the list above.')
  process.exit(0)
}

const confirm = Number(arg('confirm'))
if (!Number.isFinite(confirm) || confirm !== candidates.length) {
  console.error(`\nrefusing: --confirm ${arg('confirm')} does not match the ${candidates.length} accounts listed above`)
  process.exit(2)
}

let removed = 0
for (const user of candidates) {
  const res = await fetch(`${BASE}/api/admin/v1/users/${user.user_id}`, {
    method: 'DELETE',
    headers: auth(accessToken),
  })
  if (res.status >= 400) {
    console.log(`  FAIL ${user.user_id} → ${res.status}`)
    continue
  }
  removed += 1
}
console.log(`\nremoved ${removed}/${candidates.length}`)
process.exit(removed === candidates.length ? 0 : 1)
