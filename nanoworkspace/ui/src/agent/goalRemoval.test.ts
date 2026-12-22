// The long-running goal removal, pinned against the tree: the package has no
// DOM, so the absence the acceptance checks rely on is asserted as text and as
// file existence (AC-1..AC-5).

import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), 'utf8')

const agentPage = read('./pages/AgentPage.tsx')
const composer = read('./composer/trailingAction.ts')
const chat = [
  read('./components/chat/MessageList.tsx'),
  read('./components/chat/ComposerFrame.tsx'),
  read('./components/channel/ChannelHeader.tsx'),
  read('./components/channel/ChannelView.tsx'),
]

describe('goal removal (AC-1..AC-5)', () => {
  it('no goal panel in the manifest or the workbench registry', () => {
    const manifest = JSON.parse(read('../../public/plugin.json'))
    const panels = manifest.panels as Array<{ id: string; title: Record<string, string> }>
    expect(panels.map((panel) => panel.id)).not.toContain('tasks')
    expect(panels.some((panel) => Object.values(panel.title ?? {}).includes('目标'))).toBe(false)
    expect(agentPage).not.toContain("'tasks'")
    expect(existsSync(fileURLToPath(new URL('./components/goal', import.meta.url)))).toBe(false)
    expect(existsSync(fileURLToPath(new URL('./components/tasks', import.meta.url)))).toBe(false)
  })

  it('no goal banner, status control, round, judge or end card', () => {
    expect(agentPage).not.toMatch(/from '\.\.\/components\/goal\//)
    expect(agentPage).not.toContain('GoalStatusControl')
    expect(agentPage).not.toContain('GoalBanner')
    expect(agentPage).not.toContain('GoalStatusBar')
    expect(agentPage).not.toContain('GoalIntakeProgress')
    for (const src of chat) {
      expect(src).not.toMatch(/from '\.\.\/goal\//)
      expect(src).not.toContain('GoalJudgeCard')
      expect(src).not.toContain('GoalRoundPrompt')
      expect(src).not.toContain('GoalStatusCapsule')
    }
    expect(agentPage + chat.join('\n')).not.toMatch(/goal\.(banner|round|judge|end|speaker)/)
  })

  it('no plan-to-goal entry and no goal instruction', () => {
    expect(composer).not.toContain('goalRunning')
    expect(agentPage).not.toContain("goal.create")
    expect(agentPage).not.toContain('设定长程目标')
    expect(agentPage).not.toContain('生成长程目标')
    expect(agentPage).not.toContain('data-goal-create-entry')
    expect(agentPage).toContain('COMPOSER_INSTRUCTIONS')
    expect(agentPage).toContain("labelKey: 'composer.instructions.compact'")
    expect(read('./composer/trailingAction.ts')).toContain("'stop-turn'")
  })

  it('no goal draft, confirm sheet or describe flow', () => {
    for (const name of ['GoalDraft.tsx', 'GoalConfirmSheet.tsx', 'GoalCreate.tsx']) {
      expect(existsSync(fileURLToPath(new URL(`./components/goal/${name}`, import.meta.url)))).toBe(false)
    }
    expect(agentPage).not.toContain('goal.draft')
    expect(agentPage).not.toContain('补齐这个长程目标')
    expect(agentPage).not.toContain('data-goal-describe')
    expect(agentPage).not.toContain('goalStage')
  })

  it('no goal status counter anywhere in the module', () => {
    for (const rel of ['./pages/AgentPage.tsx', './workbench/StatusBar.tsx', './components/agent/AgentListItem.tsx']) {
      const src = read(rel)
      expect(src, rel).not.toContain('GoalStatusCapsule')
      expect(src, rel).not.toContain('GoalStatusBar')
      expect(src, rel).not.toContain('个目标运行中')
      expect(src, rel).not.toContain('个排队')
    }
  })
})
