// The six acceptance conditions of plans/channel-agent-batch2.md, in one run.
//
//   node scripts/demo/acceptance/all.mjs
//
// Each condition is its own script with its own exit code; this file only runs
// them in order, prints each one's last line and exit code, and fails if any of
// them fails. It never replaces a condition's own judgement: the numbers in the
// report come from the child's output, not from this file's opinion.
import { spawnSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))

// accept.mjs is the demo harness's own file, one directory up; the rest are the
// acceptance scripts beside this one.
const STEPS = [
  ['(1) 纯登录见 NanoSec', 'new-account.mjs'],
  ['(2) 能力中心三计数', 'admin-capabilities.mjs'],
  ['(3) 频道复用单聊外壳 + 群头', 'thread-pane.mjs'],
  ['(4) 6 人频道互投 + 停止', '../accept.mjs'],
  ['(5) 侧栏两类同屏 + 两类可钉', 'sidebar-objects.mjs'],
  // The sidebar's inline list: new-conversation first, show-all in place, row delete.
  ['(S) 侧栏内联会话：新会话/展开/删除', 'inline-sessions.mjs'],
  ['(6) 手机 4 tab、频道第三个「成员」', 'mobile-channel-tabs.mjs'],
  // A / B / C 组：一套外壳、六部件、回合与成员面板
  ['(A) 单聊与频道同一套外壳', 'shell-parity.mjs'],
  ['(B) 消息六部件', 'channel-parts.mjs'],
  ['(C1) 占位收敛与群头进度', 'channel-round.mjs'],
  ['(C2) 成员面板与暂停', 'channel-members.mjs'],
  // The channel list: group chats first, the direct messages folded at its foot.
  ['(7) 频道列表私聊折叠', 'dm-fold.mjs'],
  // This batch: a hidden dock comes back on one click, and the unread dot is
  // labelled in both languages instead of showing its key.
  ['(9) dock 隐藏后一次恢复', 'dock-restore.mjs'],
  ['(10) 未读文案两语言', 'unread-label.mjs'],
  // The business-unit backlog: the page, the state machine and the hand-over
  // chains, over the same routes the page uses. Slow (a real browser) and needs
  // DEMO_PASSWORD; it prints its own 20-item tally.
  ['(8) 待办端到端（BU Todo）', 'todo.mjs'],
  // D 组：真实频道的风暴守护（慢：默认 8 分钟采样）
  ['(D) 消息风暴守护', 'thread-storm.mjs', ['--minutes', '6']],
]

const results = []
for (const [label, script, extra] of STEPS) {
  const started = Date.now()
  const args = [path.join(here, script), ...(extra ?? [])]
  const run = spawnSync(process.execPath, args, { encoding: 'utf8' })
  const out = `${run.stdout ?? ''}${run.stderr ?? ''}`.trimEnd().split('\n')
  const last = out[out.length - 1] ?? ''
  const ok = run.status === 0
  results.push({ label, script, ok, status: run.status })
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${label} — ${last}  [${script}, exit ${run.status}, ${Math.round((Date.now() - started) / 1000)}s]`)
  if (!ok) {
    // The child's own words, not this file's opinion of them.
    console.log(out.slice(-8).map((line) => `     | ${line}`).join('\n'))
  }
}

const failed = results.filter((r) => !r.ok)
console.log(`\n${failed.length === 0 ? 'ok  ' : 'FAIL'} acceptance ${results.length - failed.length}/${results.length}`)
process.exit(failed.length === 0 ? 0 : 1)
