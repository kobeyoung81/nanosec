import { describe, expect, it } from 'vitest'
import {
  formatToolArgs,
  groupTaskMessages,
  messagesFromProvider,
  parseProviderMessages,
  runSummary,
  type ProviderMessage,
  type TaskMessage,
} from './sessionMessages'

const sample: ProviderMessage[] = [
  { role: 'user', content: 'do the task' },
  { role: 'thought', content: 'think first', thought_elapsed_ms: 1500 },
  {
    role: 'assistant',
    tool_calls: [
      { id: 'c1', name: 'read', arguments: '{"path":"a.md"}' },
      { id: 'c2', name: 'bash', arguments: 'ls' },
    ],
  },
  { role: 'tool', tool_call_id: 'c1', content: 'file body' },
  { role: 'tool', tool_call_id: 'c2', content: 'a.md' },
  { role: 'assistant', content: 'done' },
]

function kindOf(m: TaskMessage): string {
  return m.role === 'assistant' ? `assistant:${m.kind}` : m.role
}

describe('task session messages', () => {
  it('decodes a blob and tolerates malformed input', () => {
    expect(parseProviderMessages(JSON.stringify(sample))).toHaveLength(sample.length)
    expect(parseProviderMessages('not json')).toEqual([])
    expect(parseProviderMessages('')).toEqual([])
  })

  it('pairs tool results by call id and folds consecutive calls into one group', () => {
    const out = messagesFromProvider(sample, 'p0')
    expect(out.map(kindOf)).toEqual(['user', 'assistant:thought', 'assistant:tool_group', 'assistant:content'])
    const group = out[2]
    if (group.role !== 'assistant' || group.kind !== 'tool_group') throw new Error('expected tool_group')
    expect(group.tools).toEqual([
      { id: 'c1', name: 'read', args: '{"path":"a.md"}', result: 'file body' },
      { id: 'c2', name: 'bash', args: 'ls', result: 'a.md' },
    ])
  })

  it('carries the thought duration', () => {
    const out = messagesFromProvider(sample, 'p0')
    const thought = out[1]
    if (thought.role !== 'assistant' || thought.kind !== 'thought') throw new Error('expected thought')
    expect(thought.elapsedMs).toBe(1500)
  })

  it('skips empty assistant rows', () => {
    const out = messagesFromProvider([{ role: 'assistant', content: '   ' }, { role: 'assistant', content: 'hi' }], 'p0')
    expect(out).toHaveLength(1)
    const first = out[0]
    expect(first.role === 'assistant' && first.kind === 'content' ? first.content : '').toBe('hi')
  })

  it('groups a run of thought and tool rows into one foldable block', () => {
    const out = messagesFromProvider(sample, 'p0')
    const groups = groupTaskMessages(out)
    expect(groups.map((g) => (g.run ? `run(${g.run.length})` : g.message ? kindOf(g.message) : ''))).toEqual([
      'user',
      'run(2)',
      'assistant:content',
    ])
    const summary = runSummary(groups[1].run ?? [])
    expect(summary).toEqual({ elapsedMs: 1500, thoughtCount: 1, toolCount: 2 })
  })

  it('pretty-prints JSON arguments and leaves non-JSON alone', () => {
    expect(formatToolArgs('{"a":1}')).toBe('{\n  "a": 1\n}')
    expect(formatToolArgs('ls -la')).toBe('ls -la')
  })
})
