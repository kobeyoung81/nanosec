import { describe, expect, it } from 'vitest'

import {
  browseResolutionKind,
  isProtectedEntry,
  parentPath,
  resolveUserBrowsePath,
  selectionGate,
} from './userFilePath'

const readable = (allowed: string[]) => async (candidate: string) => allowed.includes(candidate)

describe('parentPath', () => {
  it('walks up to the data root and stops there', () => {
    expect(parentPath('')).toBeNull()
    expect(parentPath('agents')).toBe('')
    expect(parentPath('agents/x/workspace')).toBe('agents/x')
  })
})

describe('selectionGate', () => {
  it('is ready as soon as an agent is selected', () => {
    expect(selectionGate('a', 0, true, true)).toBe('ready')
    expect(selectionGate('a', 2, false, false)).toBe('ready')
  })

  it('waits while loading and while a cached list has no selection yet', () => {
    expect(selectionGate(null, 0, true, false)).toBe('wait')
    expect(selectionGate(null, 2, false, false)).toBe('wait')
  })

  it('is ready when there is confirmed to be no agent', () => {
    expect(selectionGate(null, 0, false, false)).toBe('ready')
    expect(selectionGate(null, 2, false, true)).toBe('ready')
  })

  it('tells the cached-list window apart from a failed list', () => {
    // Same inputs except agentsError: the window must wait, the failure is a
    // confirmed empty state.
    expect(selectionGate(null, 2, false, false)).toBe('wait')
    expect(selectionGate(null, 2, false, true)).toBe('ready')
  })
})

describe('browseResolutionKind', () => {
  it('resolves initial first, then switches on a different agent', () => {
    expect(browseResolutionKind(false, null, 'a')).toBe('initial')
    expect(browseResolutionKind(true, null, null)).toBe('none')
    expect(browseResolutionKind(true, null, 'a')).toBe('switch')
    expect(browseResolutionKind(true, 'a', 'a')).toBe('none')
    expect(browseResolutionKind(true, 'a', 'b')).toBe('switch')
  })
})

describe('resolveUserBrowsePath', () => {
  it('initial: uses the remembered path when readable, the agent home when not', async () => {
    expect(
      await resolveUserBrowsePath({ kind: 'initial', remembered: 'agents/x', defaultPath: 'agents/b', readable: readable(['agents/x']) }),
    ).toBe('agents/x')
    expect(
      await resolveUserBrowsePath({ kind: 'initial', remembered: 'agents/gone', defaultPath: 'agents/b', readable: readable(['agents/b']) }),
    ).toBe('agents/b')
    expect(
      await resolveUserBrowsePath({ kind: 'initial', remembered: 'agents/gone', defaultPath: 'agents/b', readable: readable([]) }),
    ).toBe('agents/gone')
    expect(await resolveUserBrowsePath({ kind: 'initial', remembered: null, defaultPath: 'agents/b', readable: readable([]) })).toBe('agents/b')
    expect(await resolveUserBrowsePath({ kind: 'initial', remembered: null, defaultPath: null, readable: readable([]) })).toBe('')
  })

  it('switch: ignores memory and returns the new agent home', async () => {
    expect(
      await resolveUserBrowsePath({ kind: 'switch', remembered: '', defaultPath: 'agents/b', readable: readable(['']) }),
    ).toBe('agents/b')
    expect(await resolveUserBrowsePath({ kind: 'switch', defaultPath: null, readable: readable([]) })).toBeNull()
  })

  it('tells initial from switch on the same inputs', async () => {
    const args = { remembered: '', defaultPath: 'agents/b', readable: readable(['']) }
    expect(await resolveUserBrowsePath({ kind: 'initial', ...args })).toBe('')
    expect(await resolveUserBrowsePath({ kind: 'switch', ...args })).toBe('agents/b')
  })

  it('recover: only moves to a readable default different from the current path', async () => {
    expect(
      await resolveUserBrowsePath({ kind: 'recover', current: 'agents/gone', defaultPath: 'agents/a', readable: readable(['agents/a']) }),
    ).toBe('agents/a')
    expect(
      await resolveUserBrowsePath({ kind: 'recover', current: 'agents/a', defaultPath: 'agents/a', readable: readable(['agents/a']) }),
    ).toBeNull()
    expect(
      await resolveUserBrowsePath({ kind: 'recover', current: 'agents/gone', defaultPath: 'agents/a', readable: readable([]) }),
    ).toBeNull()
    expect(await resolveUserBrowsePath({ kind: 'recover', current: 'agents/gone', defaultPath: null, readable: readable([]) })).toBeNull()
  })
})

describe('cold start (B-1 order)', () => {
  it('waits while a cached list has no selection, then resolves initial from the first selection', async () => {
    // The list arrives from the cache, the selection only after the network
    // answer: the gate must hold the resolution until the selection exists.
    expect(selectionGate(null, 2, false, false)).toBe('wait')

    const selected = 'a'
    expect(browseResolutionKind(false, null, selected)).toBe('initial')
    const next = await resolveUserBrowsePath({
      kind: 'initial',
      remembered: null,
      defaultPath: 'agents/a',
      readable: readable(['agents/a']),
    })
    expect(next).toBe('agents/a')
  })

  it('remembered the user home wins over the agent home', async () => {
    const next = await resolveUserBrowsePath({
      kind: 'initial',
      remembered: '',
      defaultPath: 'agents/a',
      readable: readable(['', 'agents/a']),
    })
    expect(next).toBe('')
    // The agent-home shortcut target is component state, not a pure-function
    // answer: FilePanel.userScope.test.ts pins that both the initial and the
    // switch branch still assign it when memory wins (AC-13).
  })

  it('a selection after a confirmed empty state is a switch (never pinned to none)', () => {
    expect(selectionGate(null, 0, false, false)).toBe('ready')
    expect(browseResolutionKind(true, null, 'b')).toBe('switch')
  })
})

describe('isProtectedEntry (user scope walks by path)', () => {
  const dirEntry = { name: 'agent-2', is_dir: true }
  const fileEntry = { name: 'notes.txt', is_dir: false }

  it('protects the structural roots of the data root', () => {
    expect(isProtectedEntry('user', '', { name: 'agents', is_dir: true })).toBe(true)
    expect(isProtectedEntry('user', '', { name: 'sharedspace', is_dir: true })).toBe(true)
    expect(isProtectedEntry('user', '', { name: '.bashrc', is_dir: false })).toBe(false)
    expect(isProtectedEntry('user', '', { name: 'media', is_dir: true })).toBe(false)
  })

  it('protects every direct child of agents and the registry', () => {
    expect(isProtectedEntry('user', 'agents', dirEntry)).toBe(true)
    expect(isProtectedEntry('user', 'agents', { name: '.homes.json', is_dir: false })).toBe(true)
    expect(isProtectedEntry('user', 'agents', fileEntry)).toBe(false)
  })

  it('protects the agent home roots and runtime entries', () => {
    expect(isProtectedEntry('user', 'agents/x', { name: 'agent', is_dir: true })).toBe(true)
    expect(isProtectedEntry('user', 'agents/x', { name: 'sharedspace', is_dir: true })).toBe(true)
    expect(isProtectedEntry('user', 'agents/x', { name: 'marker-a.txt', is_dir: false })).toBe(false)
    expect(isProtectedEntry('user', 'agents/x', { name: 'workspace', is_dir: true })).toBe(false)
    expect(isProtectedEntry('user', 'agents/x/agent', { name: 'sessions', is_dir: true })).toBe(true)
    expect(isProtectedEntry('user', 'agents/x/agent', { name: 'media', is_dir: true })).toBe(true)
    expect(isProtectedEntry('user', 'agents/x/agent', { name: 'cron.json', is_dir: false })).toBe(true)
    expect(isProtectedEntry('user', 'agents/x/agent', { name: 'AGENT.md', is_dir: false })).toBe(false)
    expect(isProtectedEntry('user', 'agents/x/workspace', { name: 'agent', is_dir: true })).toBe(false)
  })

  it('keeps the legacy name set for the agent scope', () => {
    for (const name of ['sharedspace', 'agent', 'sessions', 'cron.json', 'media']) {
      expect(isProtectedEntry('agent', 'whatever', { name, is_dir: false })).toBe(true)
    }
    expect(isProtectedEntry('agent', 'whatever', { name: 'notes.txt', is_dir: false })).toBe(false)
  })
})
