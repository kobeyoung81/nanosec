import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import { setHost, type Host } from '../host'
import { readAgentPath, readUserPath, writeAgentPath, writeUserPath } from './browsingPath'

class MemoryStorage {
  private map = new Map<string, string>()
  get length() {
    return this.map.size
  }
  getItem(key: string) {
    return this.map.has(key) ? (this.map.get(key) as string) : null
  }
  setItem(key: string, value: string) {
    this.map.set(key, String(value))
  }
  removeItem(key: string) {
    this.map.delete(key)
  }
  clear() {
    this.map.clear()
  }
  key(index: number) {
    return [...this.map.keys()][index] ?? null
  }
}

beforeEach(() => {
  ;(globalThis as { localStorage?: unknown }).localStorage = new MemoryStorage()
  setHost({ userId: 'u1' } as unknown as Host)
})

afterEach(() => {
  delete (globalThis as { localStorage?: unknown }).localStorage
  setHost({ userId: '' } as unknown as Host)
})

describe('user-scoped browsing memory', () => {
  it('writes the path under the per-user key and reads it back', () => {
    writeUserPath('fileBrowser', 'agents/x')
    const storage = globalThis.localStorage as MemoryStorage
    expect(storage.getItem('nanosec.portal.u.u1.fileBrowser.path')).toBe('agents/x')
    expect(readUserPath('fileBrowser')).toBe('agents/x')
  })

  it('keeps an empty string as a real remembered value, distinct from no memory', () => {
    expect(readUserPath('gitBrowser')).toBeNull()
    writeUserPath('gitBrowser', '')
    expect(readUserPath('gitBrowser')).toBe('')
  })

  it('leaves the retired per-agent map alone', () => {
    const storage = globalThis.localStorage as MemoryStorage
    writeUserPath('fileBrowser', 'agents/x')
    expect(storage.getItem('nanosec.portal.u.u1.fileBrowser.pathByAgent')).toBeNull()

    writeAgentPath('fileBrowser', 'agent-1', 'agents/agent-1')
    writeUserPath('fileBrowser', 'agents/y')
    expect(readAgentPath('fileBrowser', 'agent-1')).toBe('agents/agent-1')
  })

  it('keeps the per-agent memory working for the full-page browser', () => {
    writeAgentPath('fileBrowser', 'agent-1', '')
    expect(readAgentPath('fileBrowser', 'agent-1')).toBe('')
    expect(readAgentPath('fileBrowser', null)).toBeNull()
  })
})
