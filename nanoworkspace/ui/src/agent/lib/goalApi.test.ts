import { describe, expect, it } from 'vitest'

import { goalIsInterrupted, goalsRequestPath, pickGoalForSession, type Goal } from './goalApi'

// A brand-new conversation has no session key yet. Asking for "this
// conversation's goals" with `session_key=` made the server answer with every
// goal the account owns, so the new conversation showed another one's progress
// and the composer lost its build/plan switch.
describe('goalsRequestPath', () => {
  it('asks for nothing when the conversation has no key', () => {
    expect(goalsRequestPath('')).toBeNull()
    expect(goalsRequestPath('   ')).toBeNull()
  })

  it('queries the one conversation when there is a key', () => {
    expect(goalsRequestPath('web:abc')).toBe('/goals?session_key=web%3Aabc')
  })
})

describe('pickGoalForSession', () => {
  const running: Goal = { id: 'g_1', status: 'running' } as Goal
  const finished: Goal = { id: 'g_2', status: 'achieved' } as Goal

  it('picks nothing without a key, even when goals exist', () => {
    expect(pickGoalForSession([running], '')).toBeNull()
  })

  it('prefers a goal that is still moving', () => {
    expect(pickGoalForSession([finished, running], 'web:abc')?.id).toBe('g_1')
  })
})

describe('goalIsInterrupted', () => {
  it('is true only while a failed round is still pending a retry', () => {
    expect(goalIsInterrupted({ id: 'g', status: 'running', failures: 1 } as Goal)).toBe(true)
    expect(goalIsInterrupted({ id: 'g', status: 'verifying', failures: 2 } as Goal)).toBe(true)
  })

  it('is false once the goal is parked or has no failure', () => {
    expect(goalIsInterrupted({ id: 'g', status: 'running', failures: 0 } as Goal)).toBe(false)
    expect(goalIsInterrupted({ id: 'g', status: 'paused', failures: 2 } as Goal)).toBe(false)
    expect(goalIsInterrupted(null)).toBe(false)
  })
})
