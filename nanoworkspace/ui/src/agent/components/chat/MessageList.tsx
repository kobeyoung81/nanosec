// The conversation's message rendering: one bubble per message, folded runs of
// thought + tool calls, and the four speakers' labels.
//
// It is a module of its own because two surfaces render the same transcript: the
// single-agent chat and a channel. Channel messages come from the thread ledger
// instead of a socket, but they are the same rows, and a second renderer would
// drift from this one the first time either side changed (design §5: the channel
// reuses the chat's regions and only swaps the header, the author line and the
// composer).
import { lazy, Suspense, memo, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  ChevronDown,
  HelpCircle,
  Loader2,
  MessageSquare,
  Minimize2,
  RefreshCw,
  Sparkles,
  Square,
  Wrench,
} from 'lucide-react'

import { Button } from '../ui/button'
import { GoalJudgeCard } from '../goal/GoalJudgeCard'
import { GoalRoundPrompt } from '../goal/GoalRoundPrompt'
import { parseGoalPrompt, parseJudgeResult } from '../../lib/goalMessage'
import { cn } from '../../lib/utils'
import { questionPairs } from '../../lib/questionRecord'
import { formatToolArgs } from '../../lib/toolDisplay'
import type { AvatarRef } from '../../lib/avatar'
import { IdentityAvatar } from '../avatar'
import type { AgentMessage } from '../../hooks/useAgent'

const Markdown = lazy(() => import('../ui/markdown'))

const SUGGESTION_KEYS = ['agent.suggestion1', 'agent.suggestion2', 'agent.suggestion3']

// visibleMessages drops empty assistant rows (aborted or blank completions
// persisted by older code) so the transcript shows no blank bubbles.
export function visibleMessages(messages: AgentMessage[]): AgentMessage[] {
  return messages.filter(
    (message) => !(message.role === 'assistant' && message.kind === 'content' && message.content.trim() === ''),
  )
}

// MessageGroup renders one virtual row: a collapsed think/tool run or a single
// message. The row wrapper lives in AgentWindow, which owns the virtualizer.
export const MessageGroup = memo(function MessageGroup({
  group,
  onRetry,
  authorName,
  variant = 'chat',
  authorOf,
}: {
  group: { key: string; run?: AgentMessage[]; message?: AgentMessage }
  onRetry: () => void
  /** A channel names the speaker; the single-agent chat leaves it to the tag. */
  authorName?: string
  variant?: 'chat' | 'channel'
  /** Who signed one row: the channel renderer supplies it per message. */
  authorOf?: (message: AgentMessage) => ChannelAuthor | undefined
}) {
  // The judge's verdict belongs to the round, not to the tool list: it is
  // rendered beside the row, never inside the folded group, so folding the tools
  // cannot hide the one conclusion of the round.
  const judge = useMemo(() => judgeOfGroup(group), [group])
  if (group.run) {
    return (
      <>
        <RunBlock
          messages={group.run}
          streaming={group.run.some(
            (m) => m.role === 'assistant' && (m.kind === 'thought' || m.kind === 'tool_group') && m.streaming,
          )}
        />
        {judge ? <GoalJudgeCard result={judge} /> : null}
      </>
    )
  }
  return (
    <>
      <MessageBubble
        message={group.message as AgentMessage}
        onRetry={onRetry}
        authorName={authorName}
        variant={variant}
        author={authorOf?.(group.message as AgentMessage)}
      />
      {judge ? <GoalJudgeCard result={judge} /> : null}
    </>
  )
})

// judgeOfGroup finds the round's verdict in the group's tool groups. The newest
// goal_report wins: a run can hold several tool groups, and the report is the
// last thing a round does.
function judgeOfGroup(group: { run?: AgentMessage[]; message?: AgentMessage }) {
  const messages = group.run ?? (group.message ? [group.message] : [])
  for (let i = messages.length - 1; i >= 0; i--) {
    const message = messages[i]
    if (message.role !== 'assistant' || message.kind !== 'tool_group') continue
    for (let j = message.tools.length - 1; j >= 0; j--) {
      const tool = message.tools[j]
      if (tool.name !== 'goal_report' || !tool.result) continue
      const parsed = parseJudgeResult(tool.result)
      if (parsed) return parsed
    }
  }
  return null
}

// groupMessages merges each maximal consecutive run of assistant thought /
// tool_group messages into a single run so long think→tool chains render as one
// bubble (Note 13). Runs break on user messages, final content, or an error.
export function groupMessages(messages: AgentMessage[]): { key: string; run?: AgentMessage[]; message?: AgentMessage }[] {
  const groups: { key: string; run?: AgentMessage[]; message?: AgentMessage }[] = []
  let run: AgentMessage[] = []
  const flush = () => {
    if (run.length === 0) {
      return
    }
    // A single thought/tool call renders as its own block (no merged wrapper):
    // wrapping one child produced an awkward nested collapse and a bubble that
    // did not hug its content.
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

// RunBlock renders a merged think/tool run as one collapsed bubble with a live
// status line, expanding into the full thought + tool chain.
function RunBlock({ messages, streaming }: { messages: AgentMessage[]; streaming: boolean }) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)

  const thoughtMsgs = messages.filter(
    (m): m is Extract<AgentMessage, { kind: 'thought' }> => m.role === 'assistant' && m.kind === 'thought',
  )
  const toolMsgs = messages.filter(
    (m): m is Extract<AgentMessage, { kind: 'tool_group' }> => m.role === 'assistant' && m.kind === 'tool_group',
  )
  const toolCount = toolMsgs.reduce((n, m) => n + m.tools.length, 0)
  const totalMs = thoughtMsgs.reduce((n, m) => n + (m.elapsedMs ?? 0), 0)
  const last = messages[messages.length - 1]

  let label: string
  if (streaming) {
    label =
      last?.role === 'assistant' && last.kind === 'tool_group' ? t('agent.runningTool') : t('agent.thinking')
  } else {
    const parts: string[] = []
    if (thoughtMsgs.length > 0) {
      parts.push(t('agent.thoughtFor', { duration: (totalMs / 1000).toFixed(1) }))
    }
    if (toolCount > 0) {
      parts.push(`${toolCount} ${toolCount === 1 ? t('agent.toolUsedOne') : t('agent.toolUsedOther')}`)
    }
    label = parts.join(' · ') || t('agent.thinking')
  }

  return (
    <div className="flex justify-start" data-tool-group="" data-tool-group-kind="run">
      {/* Fit to content, at every level: the card is as wide as what it holds,
          and what it holds is what decides. Expanded, that means the width of the
          widest block inside it — not the width of the transcript. The cap is
          `max-w-full` (the row, which is definite), never a percentage of the
          card itself: a percentage cap on a shrink-to-fit box compounds with the
          parent's, which is how these labels ended up wrapping. */}
      <div className="w-fit min-w-0 max-w-full overflow-hidden break-words rounded-lg rounded-bl-sm border bg-muted/20 text-sm">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex w-full items-center gap-1.5 px-2.5 py-1.5 text-left text-muted-foreground hover:bg-accent/60"
        >
          <ChevronDown className={cn('h-3 w-3 shrink-0 transition-transform', expanded ? '' : '-rotate-90')} />
          {streaming ? (
            <Loader2 className="h-3 w-3 shrink-0 animate-spin" />
          ) : toolCount > 0 && thoughtMsgs.length === 0 ? (
            <Wrench className="h-3 w-3 shrink-0" />
          ) : (
            <Sparkles className="h-3 w-3 shrink-0" />
          )}
          {/* One line, always: "thinking 12.3s · 5 tools used" is short, and a
              wrapped label was the first thing that looked broken. */}
          <span className={cn('whitespace-nowrap text-xs font-medium', streaming && 'thinking-flash')}>{label}</span>
        </button>
        {expanded ? (
          <div className="space-y-2 border-t p-2">
            {messages.map((m) => (
              <MessageBubble key={m.id} message={m} onRetry={() => {}} />
            ))}
          </div>
        ) : null}
      </div>
    </div>
  )
}

export function WelcomeHero({ fresh, onSuggestion }: { fresh?: boolean; onSuggestion: (suggestion: string) => void }) {
  const { t } = useTranslation()
  return (
    <div className="flex h-full flex-col items-center justify-center gap-4 px-4 text-center">
      <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-primary/10">
        <Sparkles className="h-7 w-7 text-primary" />
      </div>
      <div>
        <p className="text-lg font-semibold">{t('agent.welcomeTitle')}</p>
        <p className="mt-1 text-sm text-muted-foreground">{t('agent.welcomeDescription')}</p>
        {fresh ? (
          <p className="mx-auto mt-2 max-w-md text-xs text-muted-foreground/80">{t('agent.welcomeHint')}</p>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center justify-center gap-2">
        {SUGGESTION_KEYS.map((key) => {
          const suggestion = t(key)
          return (
          <button
            key={key}
            type="button"
            onClick={() => onSuggestion(suggestion)}
            className="rounded-full border px-3 py-1.5 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
          >
            {suggestion}
          </button>
          )
        })}
      </div>
    </div>
  )
}

/** Who a channel row is signed by: 界面 §6 needs more than a name. */
export type ChannelAuthor = {
  id: string
  name: string
  role?: string
  at?: string
  /** The pick from the atlas or the uploaded image; absent means the fallback. */
  avatar?: AvatarRef
}

function clockOf(iso?: string): string | null {
  if (!iso) return null
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return null
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

// The portrait is the picked avatar when there is one and the stable initial
// circle otherwise (components/avatar.tsx owns both branches).
function AuthorAvatar({ author }: { author: ChannelAuthor }) {
  return <IdentityAvatar avatar={author.avatar} id={author.id} name={author.name} size={24} className="size-6" />
}

// The author line 界面 §6 describes: 24px initial, 12/600 name, 9px role badge,
// 10.5px time — all one step smaller than the body. The reader's own row has no
// avatar; the design keeps that asymmetry so a long thread reads as "them" and
// "me" at a glance.
function ChannelAuthorRow({ author, own }: { author: ChannelAuthor; own: boolean }) {
  const clock = clockOf(author.at)
  return (
    <div className={cn('mb-0.5 flex items-center gap-1.5', own && 'flex-row-reverse')}>
      {own ? null : <AuthorAvatar author={author} />}
      {/* data-author stays: the channel's older contract counted it per message,
          and the acceptance harness still does. data-author-name is the new,
          narrower hook the six-part check reads. */}
      <span data-author={author.name} data-author-name="" className="text-xs font-semibold text-foreground/90">
        {author.name}
      </span>
      {author.role ? (
        <span
          data-author-role={author.role}
          className="rounded bg-muted px-1 py-px text-[9px] uppercase leading-none text-muted-foreground"
        >
          {author.role}
        </span>
      ) : null}
      {clock ? (
        <span data-message-time="" className="text-[10.5px] tabular-nums text-muted-foreground/70">
          {clock}
        </span>
      ) : null}
    </div>
  )
}

const MessageBubble = memo(function MessageBubble({
  message,
  onRetry,
  authorName,
  variant = 'chat',
  author,
}: {
  message: AgentMessage
  onRetry: () => void
  /** A channel names the speaker; the single-agent chat leaves it to the tag. */
  authorName?: string
  variant?: 'chat' | 'channel'
  author?: ChannelAuthor
}) {
  const isUser = message.role === 'user'
  if (isUser) {
    // A goal round's brief arrives as an inbound message, so it lands in the
    // transcript as a user message. It is the platform talking, not the reader:
    // rendering it in the user's bubble is what made the two indistinguishable.
    const prompt = parseGoalPrompt(message.content)
    if (prompt) {
      return <GoalRoundPrompt prompt={prompt} content={message.content} />
    }
    // The bubble is a pale tint carrying ordinary foreground text: the markdown
    // colours come from the theme's prose palette (dark:prose-invert included).
    // Forcing prose-invert here is what used to render light grey text on the
    // saturated primary, so the contrast was well under 4.5:1.
    const own = variant === 'channel' ? author : undefined
    return (
      <div className="flex flex-col items-end gap-0.5">
        {own ? (
          <ChannelAuthorRow author={own} own />
        ) : (
          <SpeakerTag kind="you" name={authorName} />
        )}
        <div
          data-user-message=""
          className={
            variant === 'channel'
              ? 'min-w-0 max-w-[78%] break-words rounded-[8px] rounded-br-[3px] border border-user-message-border bg-user-message px-[10px] py-[7px] text-sm leading-relaxed text-user-message-foreground [overflow-wrap:anywhere]'
              : 'min-w-0 max-w-[75%] break-words rounded-lg rounded-br-sm border border-user-message-border bg-user-message px-3 py-2 text-sm leading-relaxed text-user-message-foreground [overflow-wrap:anywhere]'
          }
        >
          {message.content ? (
            <Suspense fallback={<p className="whitespace-pre-wrap">{message.content}</p>}>
              <Markdown>{message.content}</Markdown>
            </Suspense>
          ) : null}
        </div>
      </div>
    )
  }

  switch (message.kind) {
    case 'thought':
      return <ThoughtBlock message={message} />
    case 'tool_group':
      return <ToolGroupBlock message={message} />
    case 'question':
      return <QuestionBlock message={message} />
    case 'error':
      return <ErrorBubble category={message.category} detail={message.detail} onRetry={onRetry} />
    case 'stopped':
      return <StoppedBubble />
    case 'compaction':
      return <CompactionDivider summary={message.summary} streaming={message.streaming} />
    default:
      if (variant === 'channel') {
        return (
          <div className="flex flex-col items-start gap-0.5">
            {author ? <ChannelAuthorRow author={author} own={false} /> : <SpeakerTag kind="agent" name={authorName} />}
            <div className="min-w-0 max-w-[78%] break-words rounded-[8px] rounded-bl-[3px] border bg-card px-[10px] py-[7px] text-sm leading-relaxed [overflow-wrap:anywhere]">
              {message.content ? (
                <Suspense fallback={<p className="whitespace-pre-wrap">{message.content}</p>}>
                  <Markdown>{message.content}</Markdown>
                </Suspense>
              ) : message.streaming ? (
                <p>
                  <span className="opacity-60">…</span>
                </p>
              ) : null}
            </div>
          </div>
        )
      }
      return (
        <div className="flex flex-col items-start gap-0.5">
          <SpeakerTag kind="agent" name={authorName} />
          <div className="min-w-0 max-w-full break-words rounded-lg rounded-bl-sm border bg-card px-3 py-2 text-sm leading-relaxed [overflow-wrap:anywhere]">
            {message.content ? (
              <Suspense fallback={<p className="whitespace-pre-wrap">{message.content}</p>}>
                <Markdown>{message.content}</Markdown>
              </Suspense>
            ) : message.streaming ? (
              <p>
                <span className="opacity-60">…</span>
              </p>
            ) : null}
          </div>
        </div>
      )
  }
})

// SpeakerTag names who is talking. Four speakers now share one transcript — the
// reader, the agent, the platform (a goal round's brief) and the judge (its
// verdict) — and without a name the four read as one voice. It is deliberately
// small and quiet: it labels, it does not decorate.
function SpeakerTag({ kind, name }: { kind: 'you' | 'agent'; name?: string }) {
  const { t } = useTranslation()
  return (
    <span
      className="px-1 text-[10px] leading-none text-muted-foreground/70"
      data-speaker={kind}
      data-author={name}
    >
      {name ??
        (kind === 'you' ? t('goal.speaker.you', { defaultValue: '你' }) : t('goal.speaker.agent', { defaultValue: '智能体' }))}
    </span>
  )
}

// ThoughtBlock renders the agent's reasoning. Folded by default; the label
// flashes while thoughts stream and reads "Thought for Xs" once finished.
function ThoughtBlock({ message }: { message: Extract<AgentMessage, { kind: 'thought' }> }) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  const duration = message.elapsedMs != null ? (message.elapsedMs / 1000).toFixed(1) : null
  const label = message.streaming ? t('agent.thinking') : duration != null ? t('agent.thoughtFor', { duration }) : t('agent.thinking')
  return (
    <div className="flex justify-start">
      {/* Expanded it is as wide as the reasoning, capped by the row. */}
      <div className="w-fit min-w-0 max-w-full overflow-hidden break-words rounded-lg rounded-bl-sm border bg-muted/20 text-sm">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex w-full items-center gap-1.5 px-2.5 py-1.5 text-left"
        >
          <ChevronDown className={cn('h-3 w-3 shrink-0 text-muted-foreground transition-transform', expanded ? '' : '-rotate-90')} />
          <Sparkles className="h-3 w-3 shrink-0 text-muted-foreground" />
          <span className={cn('whitespace-nowrap text-xs font-medium text-muted-foreground', message.streaming && 'thinking-flash')}>{label}</span>
        </button>
        {expanded ? (
          <div className="border-t px-3 py-2">
            <Suspense fallback={<p className="whitespace-pre-wrap text-xs leading-relaxed text-muted-foreground">{message.content}</p>}>
              <Markdown className="text-xs leading-relaxed text-muted-foreground">{message.content}</Markdown>
            </Suspense>
          </div>
        ) : null}
      </div>
    </div>
  )
}

// ToolGroupBlock renders a folded "N tools used" chip with a pop on the count,
// expanding into the ordered list of tool calls and their results. The chip hugs
// its content with a light background, and so does the expanded card: it is as
// wide as the widest call in it, not as wide as the transcript.
function ToolGroupBlock({ message }: { message: Extract<AgentMessage, { kind: 'tool_group' }> }) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  const count = message.tools.length
  return (
    <div className="flex justify-start" data-tool-group="" data-tool-group-kind="tools">
      <div className="w-fit min-w-0 max-w-full overflow-hidden break-words rounded-lg rounded-bl-sm border bg-muted/20 text-xs">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-muted-foreground hover:bg-accent/60"
        >
          <ChevronDown className={cn('h-3 w-3 shrink-0 transition-transform', expanded ? '' : '-rotate-90')} />
          <Wrench className="h-3 w-3 shrink-0" />
          <span className="whitespace-nowrap font-medium">
            <span key={count} className="count-pop inline-block">
              {count}
            </span>{' '}
            {count === 1 ? t('agent.toolUsedOne') : t('agent.toolUsedOther')}
          </span>
        </button>
        {expanded ? (
          <ul className="w-full divide-y divide-border border-t">
            {message.tools.map((tool, index) => (
              <li key={index} className="min-w-0 px-3 py-2">
                {/* The call and its arguments get a line each: arguments are
                    long (a whole file, a command) and truncating them hid the
                    one thing the reader opened the card for. */}
                <div className="flex min-w-0 items-center gap-1.5 text-muted-foreground">
                  <Wrench className="h-3 w-3 shrink-0" />
                  <span className="whitespace-nowrap font-medium text-foreground/80">{tool.name}</span>
                </div>
                {tool.args ? (
                  <pre className="mt-1 max-w-full whitespace-pre-wrap font-mono text-[11px] text-muted-foreground [overflow-wrap:anywhere]">
                    {formatToolArgs(tool.args)}
                  </pre>
                ) : null}
                {tool.result ? <ToolResultItem content={tool.result} /> : null}
              </li>
            ))}
          </ul>
        ) : null}
      </div>
    </div>
  )
}

// ToolResultItem renders a collapsed tool output block that expands on click.
// The label is a parameter because a question record shows its raw call and its
// raw result side by side.
function ToolResultItem({ content, label }: { content: string; label?: string }) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  return (
    <div className="flex justify-start">
      <div className="w-full max-w-full overflow-hidden rounded-lg rounded-bl-sm border bg-muted/40 text-xs">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex w-full items-center gap-1.5 px-3 py-1.5 text-muted-foreground hover:bg-accent/60"
        >
          <ChevronDown className={cn('h-3 w-3 transition-transform', expanded ? '' : '-rotate-90')} />
          {label ?? t('agent.toolResult')}
        </button>
        {expanded ? (
          <pre className="max-h-64 overflow-auto whitespace-pre-wrap px-3 pb-2 font-mono text-[11px] text-muted-foreground [overflow-wrap:anywhere]">
            {content}
          </pre>
        ) : null}
      </div>
    </div>
  )
}

// QuestionBlock is the record of one `question` tool call: what the agent asked
// and what the user chose. It is deliberately not part of the tool chain — the
// answer is the only copy of the user's decision, and it is what somebody
// scrolling back is looking for (nanosec consumes the reply that carries the
// question id, so the answer never becomes a user message of its own).
//
// Always open, because a question is one or two short lines: folding it would
// hide exactly the content worth keeping. The raw call and the raw result stay
// available behind the same collapsible block the tool list uses.
function QuestionBlock({ message }: { message: Extract<AgentMessage, { kind: 'question' }> }) {
  const { t } = useTranslation()
  const pairs = useMemo(() => questionPairs(message.args, message.result) ?? [], [message.args, message.result])
  return (
    <div data-question-record="" className="w-fit min-w-0 max-w-full">
      <div className="overflow-hidden rounded-lg rounded-bl-sm border bg-muted/20 text-xs">
        <div className="flex items-center gap-1.5 border-b px-3 py-1.5 text-muted-foreground">
          <HelpCircle className="h-3 w-3 shrink-0" />
          <span className="whitespace-nowrap font-medium">{t('agent.question.record')}</span>
        </div>
        <ul className="divide-y divide-border">
          {pairs.map((pair, index) => (
            <li key={index} className="min-w-0 space-y-1.5 px-3 py-2">
              <div className="flex min-w-0 items-start gap-1.5">
                {pair.header ? (
                  <span className="shrink-0 rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground">{pair.header}</span>
                ) : null}
                <span className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{pair.question}</span>
              </div>
              {/* The answer is the user's own words, so it wears the user message's
                  surface (pale tint, ordinary foreground). A primary tint reads as a
                  call to action, and on engines without color-mix() it renders as a
                  solid blue block — which is exactly how this card used to look. */}
              {pair.answer ? (
                <div
                  data-question-answer=""
                  className="rounded-md border border-user-message-border bg-user-message px-2 py-1 text-user-message-foreground"
                >
                  <div className="flex min-w-0 items-start gap-1.5">
                    <MessageSquare className="mt-0.5 h-3 w-3 shrink-0" />
                    <span className="min-w-0 font-medium [overflow-wrap:anywhere]">{pair.answer}</span>
                  </div>
                </div>
              ) : (
                <div className="rounded-md border border-dashed px-2 py-1 text-muted-foreground">
                  <div className="flex min-w-0 items-start gap-1.5">
                    <MessageSquare className="mt-0.5 h-3 w-3 shrink-0" />
                    <span className={cn(message.streaming && 'thinking-flash')}>
                      {message.streaming ? t('agent.question.awaiting') : t('agent.question.unanswered')}
                    </span>
                  </div>
                </div>
              )}
            </li>
          ))}
        </ul>
        <div className="space-y-1 border-t p-2">
          <ToolResultItem label={t('agent.toolArgs')} content={formatToolArgs(message.args)} />
          {message.result ? <ToolResultItem content={message.result} /> : null}
        </div>
      </div>
    </div>
  )
}

// StoppedBubble marks a turn the user stopped (neutral, not an error).
function StoppedBubble() {
  const { t } = useTranslation()
  return (
    <div className="flex justify-start">
      <div className="flex items-center gap-1.5 rounded-lg rounded-bl-sm border bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground">
        <Square className="h-3 w-3" />
        {t('agent.stopped')}
      </div>
    </div>
  )
}

// CompactionDivider marks a context-compaction boundary. It behaves like a
// think/tool run: collapsed by default — the flashing label and spinner are the
// progress indicator — and click-to-reveal, before the summary finishes as well
// as after. Forcing it open while the summary streamed made the one block that
// behaves differently from every other one.
function CompactionDivider({ summary, streaming }: { summary: string; streaming?: boolean }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const hasSummary = summary.trim() !== ''
  return (
    <div className="flex flex-col items-stretch gap-2">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        className="flex items-center gap-3 rounded py-0.5 text-[11px] font-medium text-muted-foreground transition-colors hover:text-foreground"
      >
        <span className="h-px flex-1 bg-border" />
        <span className="flex items-center gap-1">
          {streaming ? <Loader2 className="h-3 w-3 animate-spin" /> : <Minimize2 className="h-3 w-3" />}
          <span className={cn(streaming && 'thinking-flash')}>
            {streaming ? t('agent.compacting') : t('agent.compaction')}
          </span>
          <ChevronDown className={cn('h-3 w-3 transition-transform', open ? '' : '-rotate-90')} />
        </span>
        <span className="h-px flex-1 bg-border" />
      </button>
      {open ? (
        hasSummary ? (
          <div className="max-h-64 overflow-y-auto rounded-lg border bg-muted/20 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
            <Suspense fallback={<p className="whitespace-pre-wrap">{summary}</p>}>
              <Markdown className="text-xs leading-relaxed text-muted-foreground">{summary}</Markdown>
            </Suspense>
          </div>
        ) : (
          <div className="px-3 py-1 text-xs text-muted-foreground">
            <span className="opacity-60">…</span>
          </div>
        )
      ) : null}
    </div>
  )
}

// ErrorBubble renders a failed turn inline in the message flow: localized
// category text, the sanitized detail (if any), and a retry affordance. It is
// intentionally part of the transcript so the failure is visible on every
// screen size — the header pill only covers connection-level problems.
function ErrorBubble({ category, detail, onRetry }: { category: string; detail: string; onRetry: () => void }) {
  const { t } = useTranslation()
  const message = t(`enums.llmError.${category}`, { defaultValue: t('enums.llmError.internal') })
  return (
    <div className="flex justify-start">
      <div className="w-fit min-w-0 max-w-[85%] break-words rounded-lg rounded-bl-sm border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm [overflow-wrap:anywhere]">
        <div className="flex items-center gap-1.5 text-destructive">
          <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
          <span className="font-medium">{message}</span>
        </div>
        {detail ? <p className="mt-1 font-mono text-[11px] leading-relaxed text-muted-foreground">{detail}</p> : null}
        <Button variant="outline" size="sm" className="mt-2 h-7 px-2.5 text-xs" onClick={onRetry}>
          <RefreshCw className="h-3 w-3" />
          {t('agent.errorRetry')}
        </Button>
      </div>
    </div>
  )
}
