// Rebuilding the task's process view from the session's persisted provider
// messages (the same blob the workspace chat renders).
//
// The stored array holds user and assistant content, role:"thought" rows, an
// assistant message carrying tool_calls and the role:"tool" rows that answer
// them. This module owns the mapping from that array to what the read-only
// process drawer shows: thoughts stay separate rows (they carry the elapsed
// time), and the tool calls between them are batched into one group.

function messageId(prefix: string, index: number): string {
  return `${prefix}-${index}`
}

export type TaskTool = { id: string; name: string; args: string; result: string }

export type TaskMessage =
  | { id: string; role: 'user'; content: string }
  | { id: string; role: 'assistant'; kind: 'thought'; content: string; elapsedMs?: number }
  | { id: string; role: 'assistant'; kind: 'tool_group'; tools: TaskTool[] }
  | { id: string; role: 'assistant'; kind: 'content'; content: string }
  | { id: string; role: 'assistant'; kind: 'error'; category: string; detail: string }
  | { id: string; role: 'assistant'; kind: 'compaction'; summary: string }

export type ProviderMessage = {
  role: string
  content?: unknown
  tool_calls?: { id: string; name: string; arguments: string }[]
  tool_call_id?: string
  timestamp?: string
  thought_elapsed_ms?: number
  detail?: string
}

function strContent(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

// parseProviderMessages decodes a session's persisted message blob. Malformed
// or absent data yields an empty array instead of throwing into the drawer.
export function parseProviderMessages(raw: string): ProviderMessage[] {
  try {
    const parsed = JSON.parse(raw) as ProviderMessage[]
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

// formatToolArgs pretty-prints JSON arguments. Anything that is not JSON is
// shown exactly as the model sent it.
export function formatToolArgs(raw: string): string {
  const trimmed = raw.trim()
  if (trimmed === '') {
    return raw
  }
  try {
    const parsed: unknown = JSON.parse(trimmed)
    if (parsed && typeof parsed === 'object') {
      return JSON.stringify(parsed, null, 2)
    }
  } catch {
    // Not JSON: show the text as it is.
  }
  return raw
}

// messagesFromProvider maps the persisted provider message array to the drawer
// rows. Consecutive assistant(tool_calls) rows accumulate into one tool_group
// whose tool results are matched by tool_call_id.
export function messagesFromProvider(parsed: ProviderMessage[], idPrefix: string): TaskMessage[] {
  const out: TaskMessage[] = []
  let toolGroup: TaskTool[] | null = null

  const toolResults = new Map<string, string>()
  for (const m of parsed) {
    if (m.role === 'tool' && m.tool_call_id) {
      toolResults.set(m.tool_call_id, strContent(m.content))
    }
  }

  const flushTools = () => {
    if (toolGroup) {
      out.push({ id: messageId(idPrefix, out.length), role: 'assistant', kind: 'tool_group', tools: toolGroup })
      toolGroup = null
    }
  }

  for (let i = 0; i < parsed.length; i++) {
    const m = parsed[i]
    if (m.role === 'user') {
      flushTools()
      out.push({ id: messageId(idPrefix, out.length), role: 'user', content: strContent(m.content) })
    } else if (m.role === 'error') {
      flushTools()
      out.push({
        id: messageId(idPrefix, out.length),
        role: 'assistant',
        kind: 'error',
        category: strContent(m.content),
        detail: m.detail ?? '',
      })
    } else if (m.role === 'thought') {
      flushTools()
      const next = parsed[i + 1]
      let elapsedMs: number | undefined
      if (typeof m.thought_elapsed_ms === 'number' && m.thought_elapsed_ms > 0) {
        elapsedMs = m.thought_elapsed_ms
      } else if (m.timestamp && next?.timestamp) {
        const end = Date.parse(next.timestamp)
        const start = Date.parse(m.timestamp)
        if (Number.isFinite(end) && Number.isFinite(start) && end >= start) {
          elapsedMs = end - start
        }
      }
      out.push({ id: messageId(idPrefix, out.length), role: 'assistant', kind: 'thought', content: strContent(m.content), elapsedMs })
    } else if (m.role === 'compaction') {
      flushTools()
      out.push({ id: messageId(idPrefix, out.length), role: 'assistant', kind: 'compaction', summary: strContent(m.content) })
    } else if (m.role === 'assistant') {
      const narration = strContent(m.content)
      if (m.tool_calls && m.tool_calls.length > 0) {
        if (narration) {
          flushTools()
          out.push({ id: messageId(idPrefix, out.length), role: 'assistant', kind: 'content', content: narration })
        }
        if (!toolGroup) {
          toolGroup = []
        }
        for (const tc of m.tool_calls) {
          toolGroup.push({ id: tc.id, name: tc.name, args: tc.arguments, result: toolResults.get(tc.id) ?? '' })
        }
      } else {
        flushTools()
        // Aborted turns persist empty assistant rows; the drawer skips them
        // instead of showing a blank bubble.
        if (narration.trim() !== '') {
          out.push({ id: messageId(idPrefix, out.length), role: 'assistant', kind: 'content', content: narration })
        }
      }
    }
    // tool rows are folded into the open tool group via toolResults
  }
  flushTools()
  return out
}

// TaskGroup mirrors the chat's grouping: a maximal run of thought/tool_group
// rows collapses into one bubble, while single rows and everything else stay
// their own block.
export type TaskGroup = { key: string; run?: TaskMessage[]; message?: TaskMessage }

export function groupTaskMessages(messages: TaskMessage[]): TaskGroup[] {
  const groups: TaskGroup[] = []
  let run: TaskMessage[] = []
  const flush = () => {
    if (run.length === 0) {
      return
    }
    if (run.length === 1) {
      groups.push({ key: run[0].id, message: run[0] })
    } else {
      groups.push({ key: `run-${run[0].id}`, run })
    }
    run = []
  }
  for (const message of messages) {
    const isRunMessage =
      message.role === 'assistant' && (message.kind === 'thought' || message.kind === 'tool_group')
    if (isRunMessage) {
      run.push(message)
    } else {
      flush()
      groups.push({ key: message.id, message })
    }
  }
  flush()
  return groups
}

// runSummary counts what a folded run holds so the collapsed line can say
// "thought for Xs · N tools" without expanding.
export function runSummary(run: TaskMessage[]): { elapsedMs: number; thoughtCount: number; toolCount: number } {
  let elapsedMs = 0
  let thoughtCount = 0
  let toolCount = 0
  for (const m of run) {
    if (m.role === 'assistant' && m.kind === 'thought') {
      thoughtCount++
      elapsedMs += m.elapsedMs ?? 0
    } else if (m.role === 'assistant' && m.kind === 'tool_group') {
      toolCount += m.tools.length
    }
  }
  return { elapsedMs, thoughtCount, toolCount }
}
