import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(fileURLToPath(new URL('./InlineAgentSessions.tsx', import.meta.url)), 'utf8')

describe('inline session waiting marker', () => {
  it('shows the waiting marker and queued count only when the row says so', () => {
    expect(source).toContain('{session.awaiting_answer ? (')
    expect(source).toContain("t('agent.question.waiting')")
    expect(source).toContain("t('agent.question.queued'")
    expect(source).toContain('(session.queued_messages ?? 0) > 0')
  })
})
