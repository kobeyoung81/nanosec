// Threads are the conversation domain's data, reached through nanoworkspace's
// own API (nginx routes /api/v1/workspace/ straight there). This module is the
// browser's only entry point for them.
//
// The domain's names are channel / topic / message; the chat components were
// written against thread / message, so this file is also the adapter: one
// channel is listed as one row, and opening it opens its newest topic. That
// keeps ChannelView, the header and the members drawer unchanged while the
// ledger behind them moved.

import { deleteJson, fetchJson, postJson, putJson } from './api'
import type { Goal } from './goalApi'

const CONV_BASE = '/api/v1/workspace'

export type ThreadMember = {
  kind: 'user' | 'agent'
  id: string
  /** The display name snapshotted on the member row (no lookup at read time). */
  name?: string
  /** Set by the per-member brake; a paused member receives nothing (协作 §6.4). */
  paused_at?: string | null
}

export type ThreadMessage = {
  id: string
  thread_id: string
  seq: number
  author_kind: 'user' | 'agent' | 'system'
  author_id: string
  /** post | system on a topic; thought | tool_use | tool_result in a private thread. */
  kind?: string
  content: string
  mentions?: string[]
  unanswered?: string[]
  /** Members the message was queued for (the human message carries it). */
  delivered_to?: string[]
  /** Members that read it and chose silence — ids only, never rendered. */
  silent_by?: string[]
  created_at: string
}

export type Thread = {
  id: string
  owner_id: string
  kind: string
  /** The channel this topic belongs to (empty on a private thread). */
  channelID?: string
  /** open | closed | archived */
  state?: string
  /** Anything newer than this reader's mark (server-side read position). */
  unread?: boolean
  lastReadSeq?: number
  /** Two agents talking to each other: the owner reads, but is not a member. */
  dm?: boolean
  title: string
  members: ThreadMember[]
  muted_at?: string
  muted_by?: string
  muted_reason?: string
  created_at: string
  updated_at: string
  /** The goal this topic claimed (the doc's topic-level task_ref). */
  task_ref?: string
  /** The goal document, sent with the open read (no second request). */
  task?: Goal | null
  /** The thread's sequence counter: the incremental read's cursor. */
  latestSeq?: number
  messages?: ThreadMessage[]
}

type ConvChannel = {
  id: string
  owner_id: string
  kind: string
  name?: string
  state?: string
  created_at: string
}

type ConvMember = {
  member_kind: string
  member_id: string
  display_name?: string
  muted_at?: string | null
}

type ConvTopic = {
  id: string
  channel_id?: string
  title?: string
  state?: string
  task_ref?: string
  next_seq?: number
  created_at: string
}

type ConvChannelRow = ConvChannel & {
  members?: ConvMember[]
  latest_topic?: ConvTopic
  last_read_seq?: number
  unread?: boolean
}

type ConvThreadPayload = {
  thread: ConvTopic
  messages?: ConvMessage[]
  channel?: ConvChannel
  members?: ConvMember[]
  latest_seq?: number
  task?: Goal
}

type ConvMessage = {
  id: string
  thread_id: string
  seq: number
  author_kind: string
  author_id: string
  author_name?: string
  kind: string
  content: string
  mentions?: string[]
  reply_to?: string
  pending_agents?: string[]
  created_at: string
}

const toMember = (m: ConvMember): ThreadMember => ({
  kind: m.member_kind === 'agent' ? 'agent' : 'user',
  id: m.member_id,
  name: m.display_name,
  paused_at: m.muted_at ?? null,
})

/**
 * A private channel with exactly two agents and no person is an agent-to-agent
 * direct message: the owner owns the channel but is not one of its members.
 */
export function isAgentDM(kind: string, members: ThreadMember[]): boolean {
  return kind === 'private' && members.length === 2 && members.every((member) => member.kind === 'agent')
}

/** Both sides name the conversation: one agent's name alone would be a lie. */
export function agentDMTitle(members: ThreadMember[]): string {
  return members.map((member) => member.name || member.id).join(' ↔ ')
}

const toMessage = (m: ConvMessage): ThreadMessage => ({
  id: m.id,
  thread_id: m.thread_id,
  seq: m.seq,
  author_kind: m.author_kind === 'human' ? 'user' : m.author_kind === 'system' ? 'system' : 'agent',
  author_id: m.author_id,
  kind: m.kind,
  content: m.content,
  mentions: m.mentions,
  // The conversation domain records who it is still waiting for on the row
  // itself; the old "unanswered" marker is the same idea.
  unanswered: m.pending_agents ?? [],
  delivered_to: m.pending_agents ?? [],
  created_at: m.created_at,
})

const toThread = (
  topic: ConvTopic,
  ch: ConvChannel,
  members: ConvMember[],
  messages?: ConvMessage[],
  latestSeq?: number,
  task?: Goal,
): Thread => {
  const list = members.map(toMember)
  const dm = isAgentDM(ch.kind, list)
  return {
    id: topic.id,
    owner_id: ch.owner_id,
    kind: ch.kind,
    channelID: ch.id,
    state: topic.state,
    dm,
    // A DM is named after both sides; a group keeps the name it was given.
    title: dm ? agentDMTitle(list) : ch.name || topic.title || '',
    members: list,
    created_at: topic.created_at,
    updated_at: topic.created_at,
    task_ref: topic.task_ref,
    task: task ?? null,
    latestSeq: latestSeq ?? topic.next_seq ?? 0,
    messages: messages?.map(toMessage),
  }
}

/**
 * One row per channel: its newest topic, so the sidebar keeps its shape. The
 * expanded list carries the roster and that topic inline — the sidebar used to
 * make one request per channel, which grew with every channel.
 */
export async function listThreads(): Promise<Thread[]> {
  const body = await fetchJson<{ channels?: ConvChannelRow[] }>('/conv/channels?expand=members,topic', CONV_BASE)
  const out: Thread[] = []
  for (const ch of body.channels ?? []) {
    const topic = ch.latest_topic
    if (!topic) {
      continue
    }
    const thread = toThread(topic, ch, ch.members ?? [])
    thread.unread = Boolean(ch.unread)
    thread.lastReadSeq = ch.last_read_seq ?? 0
    out.push(thread)
  }
  return out
}

/** Creates a channel with the given agents, and its first topic. */
export async function createThread(input: {
  kind?: string
  title: string
  memberIDs: string[]
}): Promise<Thread> {
  const created = await postJson<{ channel: ConvChannel }>(
    '/conv/channels',
    { kind: input.kind ?? 'group', name: input.title, member_ids: input.memberIDs },
    CONV_BASE,
  )
  const topic = await postJson<{ thread: ConvTopic }>(
    `/conv/channels/${encodeURIComponent(created.channel.id)}/threads`,
    { title: input.title },
    CONV_BASE,
  )
  const detail = await fetchJson<{ members?: ConvMember[] }>(
    `/conv/channels/${encodeURIComponent(created.channel.id)}`,
    CONV_BASE,
  )
  return toThread(topic.thread, created.channel, detail.members ?? [])
}

export async function getThread(threadID: string): Promise<Thread> {
  const body = await fetchJson<ConvThreadPayload>(
    `/conv/threads/${encodeURIComponent(threadID)}?limit=50`,
    CONV_BASE,
  )
  // An older server answers the thread without the roster; fall back to the
  // second request rather than breaking the pane during a rolling deploy.
  if (!body.channel) {
    const channelID = body.thread.channel_id ?? ''
    const detail = await fetchJson<{ channel: ConvChannel; members?: ConvMember[] }>(
      `/conv/channels/${encodeURIComponent(channelID)}`,
      CONV_BASE,
    )
    return toThread(body.thread, detail.channel, detail.members ?? [], body.messages ?? [], body.latest_seq)
  }
  return toThread(body.thread, body.channel, body.members ?? [], body.messages ?? [], body.latest_seq, body.task)
}

/**
 * Rows newer than afterSeq, plus the authoritative pending map: a completion
 * changes the anchor row in place (it pulls the agent), and no new row announces
 * that — a silent turn appends nothing at all.
 */
export async function getThreadAfter(
  threadID: string,
  afterSeq: number,
  limit = 100,
): Promise<{ messages: ThreadMessage[]; latestSeq?: number; pending?: Record<string, string[]> }> {
  const body = await fetchJson<{
    messages?: ConvMessage[]
    latest_seq?: number
    pending?: Record<string, string[]>
  }>(`/conv/threads/${encodeURIComponent(threadID)}?after_seq=${afterSeq}&limit=${limit}`, CONV_BASE)
  return { messages: (body.messages ?? []).map(toMessage), latestSeq: body.latest_seq, pending: body.pending }
}

/**
 * applyPending overlays the server's pending map on the rows we hold. Rows keep
 * their identity unless their marker actually changed, so a quiet poll does not
 * invalidate the whole transcript.
 */
export function applyPending(
  messages: ThreadMessage[],
  pending: Record<string, string[]> | undefined,
): ThreadMessage[] {
  if (!pending) {
    return messages
  }
  let changed = false
  const out = messages.map((message) => {
    const next = pending[message.id] ?? []
    const current = message.unanswered ?? []
    if (current.length === next.length && current.every((id, index) => id === next[index])) {
      return message
    }
    changed = true
    return { ...message, unanswered: next, delivered_to: next }
  })
  return changed ? out : messages
}

/** The page just before beforeSeq: scrolling up in a long thread. */
export async function getThreadBefore(threadID: string, beforeSeq: number, limit = 50): Promise<ThreadMessage[]> {
  const body = await fetchJson<{ messages?: ConvMessage[] }>(
    `/conv/threads/${encodeURIComponent(threadID)}?before_seq=${beforeSeq}&limit=${limit}`,
    CONV_BASE,
  )
  return (body.messages ?? []).map(toMessage)
}

export async function postThreadMessage(
  threadID: string,
  content: string,
  mentions: string[] = [],
): Promise<{ message: ThreadMessage; seq: number; delivered: number }> {
  const body = await postJson<{ message: ConvMessage; delivered?: number }>(
    `/conv/threads/${encodeURIComponent(threadID)}/messages`,
    { content, mentions },
    CONV_BASE,
  )
  return { message: toMessage(body.message), seq: body.message.seq, delivered: body.delivered ?? 0 }
}

/** Pauses or resumes one member of a channel (协作设计 §6.4). */
export async function setMemberPaused(threadID: string, agentID: string, paused: boolean): Promise<void> {
  const path = `/conv/threads/${encodeURIComponent(threadID)}/members/${encodeURIComponent(agentID)}/pause`
  if (paused) {
    await putJson(path, {}, CONV_BASE)
    return
  }
  await deleteJson(path, CONV_BASE)
}

/** The agent members, in member order — the ones that can answer. */
export function agentMembers(thread: Thread | null): ThreadMember[] {
  return (thread?.members ?? []).filter((member) => member.kind === 'agent')
}

/**
 * Who is still expected to answer: the agent members that have not written since
 * the newest human message.
 */
export function pendingRepliers(thread: Thread | null): string[] {
  if (!thread) {
    return []
  }
  const messages = thread.messages ?? []
  const lastHuman = messages.reduce((max, message) =>
    message.author_kind === 'user' && message.seq > max ? message.seq : max, 0)
  if (lastHuman === 0) {
    return []
  }
  const answered = new Set(
    messages
      .filter((message) => message.author_kind === 'agent' && message.seq > lastHuman)
      .map((message) => message.author_id),
  )
  return agentMembers(thread)
    .map((member) => member.id)
    .filter((id) => !answered.has(id))
}

/** Messages still owing an answer — the "已记未应答" rows. */
export function unansweredMessages(thread: Thread | null): ThreadMessage[] {
  return (thread?.messages ?? []).filter((message) => (message.unanswered ?? []).length > 0)
}

/**
 * The private work threads a message left behind: one per agent member, keyed by
 * the deterministic id the domain gives them (priv:<topic>:<agent>:<anchor>).
 * A 404 is not an error here — an agent that has not run yet simply has none.
 */
export async function privateThreadsFor(
  topicID: string,
  anchorID: string,
  agentIDs: string[],
): Promise<Array<{ agentID: string; rows: ThreadMessage[] }>> {
  const out: Array<{ agentID: string; rows: ThreadMessage[] }> = []
  for (const agentID of agentIDs) {
    const id = `priv:${topicID}:${agentID}:${anchorID}`
    try {
      const body = await fetchJson<{ messages?: ConvMessage[] }>(`/conv/threads/${encodeURIComponent(id)}`, CONV_BASE)
      out.push({ agentID, rows: (body.messages ?? []).map(toMessage) })
    } catch {
      // no workspace for this agent on this message
    }
  }
  return out
}

/** One topic row in the channel's topic list. */
export type TopicRow = { id: string; title?: string; state?: string; created_at: string }

/** listTopics reads one channel's topics (the drawer's data). */
export async function listTopics(channelID: string): Promise<TopicRow[]> {
  const body = await fetchJson<{ threads?: TopicRow[] }>(
    `/conv/channels/${encodeURIComponent(channelID)}`,
    CONV_BASE,
  )
  return body.threads ?? []
}

/** createTopic opens a new topic in a channel and returns its id. */
export async function createTopic(channelID: string, title: string): Promise<string> {
  const body = await postJson<{ thread: { id: string } }>(
    `/conv/channels/${encodeURIComponent(channelID)}/threads`,
    { title },
    CONV_BASE,
  )
  return body.thread?.id ?? ''
}

/** closeTopic closes one ordinary topic; a closed topic takes no new messages. */
export async function closeTopic(topicID: string): Promise<void> {
  await postJson(`/conv/threads/${encodeURIComponent(topicID)}/close`, {}, CONV_BASE)
}

/** markRead records the reader's position, so the unread dot clears everywhere. */
export async function markRead(topicID: string, seq: number): Promise<void> {
  if (seq <= 0) {
    return
  }
  await postJson(`/conv/threads/${encodeURIComponent(topicID)}/read`, { seq }, CONV_BASE)
}

/** archiveChannel hides a channel from the owner's list. */
export async function archiveChannel(channelID: string): Promise<void> {
  await postJson(`/conv/channels/${encodeURIComponent(channelID)}/archive`, {}, CONV_BASE)
}
