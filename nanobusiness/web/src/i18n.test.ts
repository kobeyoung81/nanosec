// The business keys are the one place the module and the shell meet: the
// translations live in the shell's locales, the components read them through
// ctx.t. A missing key renders the raw key, so this test compares the two trees
// and the placeholders.

import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const LOCALES = '../../../nanoportal/web/src/i18n/locales'

type Tree = Record<string, unknown>

function load(locale: string): Tree {
  const url = new URL(`${LOCALES}/${locale}.json`, import.meta.url)
  return JSON.parse(readFileSync(fileURLToPath(url), 'utf8')) as Tree
}

function flatten(tree: Tree, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(tree)) {
    const path = prefix ? `${prefix}.${key}` : key
    if (value && typeof value === 'object') Object.assign(out, flatten(value as Tree, path))
    else out[path] = String(value)
  }
  return out
}

function placeholders(text: string): string[] {
  return [...text.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort()
}

const zh = flatten(load('zh-CN'))
const en = flatten(load('en'))

describe('business i18n keys', () => {
  it('exists in both locales with the same key set', () => {
    const zhKeys = Object.keys(zh).filter((k) => k.startsWith('bu.')).sort()
    const enKeys = Object.keys(en).filter((k) => k.startsWith('bu.')).sort()
    expect(zhKeys.length).toBeGreaterThan(40)
    expect(zhKeys).toEqual(enKeys)
  })

  it('carries the six states, five block codes, three panels and the page', () => {
    for (const state of ['draft', 'active', 'paused', 'disabled', 'closed', 'archived']) {
      expect(zh[`bu.status.${state}`]).toBeTruthy()
      expect(en[`bu.status.${state}`]).toBeTruthy()
    }
    for (const code of ['waiting_join', 'inputs_missing', 'outputs_missing', 'intent_unknown', 'commitment_breached']) {
      expect(zh[`bu.block.${code}`]).toContain('{{')
      expect(en[`bu.block.${code}`]).toContain('{{')
    }
    for (const panel of ['workflows', 'tasks', 'inbox']) {
      expect(zh[`bu.panel.${panel}`]).toBeTruthy()
    }
    expect(zh['bu.console.title']).toBe('业务单元')
    expect(zh['nav.business']).toBe('业务单元')
    // The goal panel is gone (L-15): the key and the whole block are removed
    // from both locales; the scheduled-task partition takes its place.
    expect(zh['panel.goals.title']).toBeUndefined()
    expect(en['panel.goals.title']).toBeUndefined()
    expect(zh['bu.panel.partition.cron']).toBe('定时任务')
    expect(en['bu.panel.partition.cron']).toBeTruthy()
    for (const key of [
      'bu.cron.empty',
      'bu.cron.new',
      'bu.cron.select',
      'bu.cron.save',
      'bu.cron.delete',
      'bu.cron.deleteConfirm',
      'bu.cron.enable',
      'bu.cron.disable',
      'bu.cron.never',
      'bu.cron.unitDisabled',
    ]) {
      expect(zh[key], `zh missing ${key}`).toBeTruthy()
      expect(en[key], `en missing ${key}`).toBeTruthy()
    }
    expect(Object.keys(zh).filter((k) => k.startsWith('goal.') || k.startsWith('panel.goals.')).length).toBe(0)
    expect(Object.keys(en).filter((k) => k.startsWith('goal.') || k.startsWith('panel.goals.')).length).toBe(0)
    expect(zh['bu.taskState.ready']).toBeTruthy()
  })

  it('has every key the workbench panel renders', () => {
    // The panel shipped raw `bu.panel.*` keys once: they had been inserted into
    // the goal-draft block by mistake. These explicit keys keep that from
    // passing the key-set comparison above.
    const panelKeys = [
      'bu.panel.filter.running',
      'bu.panel.filter.completed',
      'bu.panel.filter.cancelled',
      'bu.panel.filter.all',
      'bu.panel.search',
      'bu.panel.searchAction',
      'bu.panel.noMatch',
      'bu.panel.clear',
      'bu.panel.pageInfo',
      'bu.panel.prev',
      'bu.panel.next',
      'bu.panel.selectRun',
      'bu.panel.completedAt',
      'bu.panel.cancelledAt',
      'bu.panel.state.cancelled',
      'bu.panel.splitLabel',
      'bu.panel.splitHint',
      'bu.panel.waiting',
      'bu.panel.neverStarted',
      'bu.panel.filter.label',
      'bu.panel.stage.label',
      'bu.panel.task.untitled',
    ]
    for (const key of panelKeys) {
      expect(zh[key], `zh missing ${key}`).toBeTruthy()
      expect(en[key], `en missing ${key}`).toBeTruthy()
    }
    for (const action of ['pause', 'resume', 'freeze', 'enable', 'close', 'archive', 'delete', 'restore']) {
      expect(zh[`bu.console.more.${action}`]).toBeTruthy()
      expect(en[`bu.console.more.${action}`]).toBeTruthy()
    }
  })

  it('carries the handoff keys and the budget sentence', () => {
    for (const key of [
      'bu.block.awaiting_ack',
      'bu.block.awaiting_human',
      'bu.taskState.assigned',
      'bu.taskState.awaiting_human',
      'bu.task.redispatch',
      'bu.task.redispatchDone',
      'bu.task.resume',
      'bu.task.resumeDone',
      'bu.task.budgetOver',
      'bu.console.kpi.awaitingHuman',
    ]) {
      expect(zh[key], `zh missing ${key}`).toBeTruthy()
      expect(en[key], `en missing ${key}`).toBeTruthy()
    }
    for (const key of ['bu.block.awaiting_ack', 'bu.block.awaiting_human']) {
      expect(zh[key]).toContain('{{')
      expect(en[key]).toContain('{{')
    }
    // The assignee is no longer promised an automatic redispatch: it goes to a
    // person, and the sentence has to say so.
    expect(zh['bu.task.assignedHint']).not.toContain('重新派发')
    expect(zh['bu.task.assignedHint']).toContain('转人工')
  })

  it('carries the rework, KPI and rename keys under the console namespace', () => {
    // These five landed under bu.kpi.* / bu.role.* once, which no code reads:
    // the panel built bu.console.kpi.* and the role form read bu.console.role.*.
    for (const key of [
      'bu.console.kpi.rework7d',
      'bu.console.kpi.dispatchToAck',
      'bu.console.kpi.ackToDeliver',
      'bu.console.role.rename',
      'bu.console.role.renameHint',
    ]) {
      expect(zh[key], `zh missing ${key}`).toBeTruthy()
      expect(en[key], `en missing ${key}`).toBeTruthy()
    }
    // The old parents must be gone, not left as dead blocks.
    expect(Object.keys(zh).some((k) => k === 'bu.kpi.rework7d' || k === 'bu.role.rename')).toBe(false)
  })

  // The shell's placeholders.test.ts only scans nanoportal's own src, so a key
  // this package reads could be missing from the locales without anyone saying
  // so. This walks the plugin's source instead.
  it('only reads keys that exist in both locales', () => {
    const sources = import.meta.glob('./**/*.{ts,tsx}', {
      query: '?raw', import: 'default', eager: true,
    }) as Record<string, string>
    const missing: string[] = []
    for (const [file, text] of Object.entries(sources)) {
      if (file.endsWith('.test.ts') || file.endsWith('.test.tsx')) continue
      for (const match of text.matchAll(/\bt\(\s*'([a-zA-Z0-9_.]+)'/g)) {
        const key = match[1]
        if (!key.includes('.')) continue
        if (!zh[key] || !en[key]) missing.push(`${file}: ${key}`)
      }
    }
    expect(missing).toEqual([])
    // The three KPI labels are built by template, so a literal scan cannot see
    // them; name the pieces here.
    for (const kpi of ['rework7d', 'dispatchToAck', 'ackToDeliver']) {
      expect(zh[`bu.console.kpi.${kpi}`]).toBeTruthy()
    }
  })

  it('carries the digest label in both locales', () => {
    expect(zh['bu.task.assetDigest.absent']).toBe('未提供摘要')
    expect(en['bu.task.assetDigest.absent']).toBe('No summary provided')
  })

  it('carries the backlog keys, the six states and the naming rule', () => {
    const todoKeys = Object.keys(zh).filter((k) => k.startsWith('bu.todo.')).sort()
    expect(todoKeys.length).toBeGreaterThan(60)
    expect(todoKeys).toEqual(Object.keys(en).filter((k) => k.startsWith('bu.todo.')).sort())
    for (const status of ['triage', 'triaged', 'schedulable', 'deferred', 'declined', 'merged', 'delivering', 'done', 'reviewed', 'archived']) {
      expect(zh[`bu.todo.status.${status}`], `zh missing ${status}`).toBeTruthy()
      expect(en[`bu.todo.status.${status}`], `en missing ${status}`).toBeTruthy()
    }
    // NFR-6: "负责人" without "单元" is ambiguous on this page, where a person can
    // also be a triage seat or a member; the assignee is a note, not a role.
    for (const key of Object.keys(zh).filter((k) => k.startsWith('bu.todo.'))) {
      if (zh[key].includes('负责人')) {
        expect(zh[key], `${key} says 负责人 without 单元`).toContain('单元负责人')
      }
    }
    expect(zh['bu.todo.field.assignee']).toBe('经办人')
    for (const role of ['owner', 'triage', 'member', 'agent', 'none']) {
      expect(zh[`bu.todo.role.${role}`]).toBeTruthy()
      expect(en[`bu.todo.role.${role}`]).toBeTruthy()
    }
  })

  it('uses the same placeholders in both locales', () => {
    for (const key of Object.keys(zh).filter((k) => k.startsWith('bu.'))) {
      expect(placeholders(zh[key])).toEqual(placeholders(en[key]))
    }
  })
  it('names the panel 任务 while the management page stays 待办', () => {
    const manifest = JSON.parse(readFileSync(fileURLToPath(new URL('../public/plugin.json', import.meta.url)), 'utf8'))
    expect(manifest.panels[0].title['zh-CN']).toBe('任务')
    expect(manifest.panels[0].title['en']).toBe('Tasks')
    expect(JSON.stringify(manifest)).not.toContain('待办与任务')
    expect(JSON.stringify({ zh, en })).not.toContain('待办与任务')
    expect(zh['bu.todo.title']).toBe('待办')
    expect(zh['bu.panel.tasks']).toBe('任务')
    const page = readFileSync(fileURLToPath(new URL('./plugin/todo.tsx', import.meta.url)), 'utf8')
    expect(page).toContain('<TodoShell')
    const shell = readFileSync(fileURLToPath(new URL('./components/todo/TodoShell.tsx', import.meta.url)), 'utf8')
    expect(shell).toContain("t('bu.todo.title')")
  })

  it('names the two partitions 待办 and 流程', () => {
    expect(zh['bu.panel.partition.todo']).toBe('待办')
    expect(zh['bu.panel.partition.run']).toBe('流程')
    expect(en['bu.panel.partition.todo']).toBeTruthy()
    expect(en['bu.panel.partition.run']).toBeTruthy()
    expect(en['bu.panel.partition.todo']).not.toBe(en['bu.panel.partition.run'])
    const tabs = readFileSync(fileURLToPath(new URL('./components/workbench/PartitionTabs.tsx', import.meta.url)), 'utf8')
    expect(tabs).toContain('t(`bu.panel.partition.${item}`)')
    expect(tabs).toContain('counts[item]')
    expect(tabs).toContain('data-partition')
  })

  it('placeholder per partition exists and differs', () => {
    expect(zh['bu.panel.todo.search']).toContain('待办')
    expect(zh['bu.panel.search']).toContain('实例')
    expect(zh['bu.panel.todo.search']).not.toBe(zh['bu.panel.search'])
    expect(en['bu.panel.todo.search']).toBeTruthy()
    expect(en['bu.panel.search']).toBeTruthy()
  })

  it('neverStarted points at the top plus', () => {
    expect(zh['bu.panel.neverStarted']).toContain('＋')
    expect(en['bu.panel.neverStarted']).toContain('+')
  })

  it('option labels keep their exact wording', () => {
    expect(zh['bu.panel.filter.running']).toBe('运行中')
    expect(zh['bu.panel.filter.completed']).toBe('已结束')
    expect(zh['bu.panel.filter.cancelled']).toBe('已叫停')
    expect(zh['bu.panel.filter.all']).toBe('全部')
    expect(zh['bu.panel.filter.label']).toBe('流程状态')
    expect(zh['bu.panel.stage.label']).toBe('阶段')
    expect(zh['bu.panel.task.untitled']).toBe('未命名')
    expect(zh['bu.todo.filter.all']).toBe('全部')
    expect(zh['bu.todo.filter.unset']).toBe('未定')
    for (const p of ['P0', 'P1', 'P2', 'P3']) expect(zh[`bu.todo.priority.${p}`]).toBe(p)
    expect(zh['bu.todo.sort.default']).toBe('默认顺序')
    expect(zh['bu.todo.sort.priority']).toBe('按优先级')
    expect(zh['bu.todo.status.triaged']).toBe('已分诊')
    expect(zh['bu.todo.status.schedulable']).toBe('可排期')
    expect(zh['bu.todo.status.deferred']).toBe('暂缓')
    expect(zh['bu.todo.status.declined']).toBe('不做')
    expect(zh['bu.todo.status.merged']).toBe('已合并')
    expect(zh['bu.todo.status.delivering']).toBe('交付中')
    expect(zh['bu.todo.status.done']).toBe('已完成')
    expect(zh['bu.todo.status.reviewed']).toBe('已回看')
  })
})
