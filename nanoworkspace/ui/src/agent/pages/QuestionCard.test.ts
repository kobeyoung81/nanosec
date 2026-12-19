import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const page = readFileSync(fileURLToPath(new URL('./AgentPage.tsx', import.meta.url)), 'utf8')

describe('QuestionCard waiting state line', () => {
  it('shows waiting and queued messages from the same session meta', () => {
    expect(page).toContain("t('agent.question.waiting')")
    expect(page).toContain("t('agent.question.queued'")
    expect(page).toContain('queuedMessages={queuedMessages ?? 0}')
    expect(page).toContain('data-question-state')
  })
})
