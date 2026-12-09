// The roster: who is in the group chat open in the pane, each agent's state in
// the current round, and its pause switch.
//
// It renders inside the header's drawer, not in a panel of its own: a group chat
// is read with its people one click away, and on a phone a panel would cost a
// whole tab. The drawer caps its height and scrolls (see ChannelHeader), so a
// long roster never pushes the transcript off the screen.

import { useTranslation } from 'react-i18next'
import { memberState, roundState } from '../../lib/channelRound'
import type { Thread } from '../../lib/threads'

export function ChannelMembersList({
  thread,
  names,
  onTogglePause,
  busy,
}: {
  thread: Thread
  /** Agent id → display name; the workbench owns the list. */
  names: Map<string, string>
  onTogglePause: (agentID: string, paused: boolean) => void
  /** A pause round-trip is in flight: the switch waits, the list does not. */
  busy: boolean
}) {
  const { t } = useTranslation()
  const round = roundState(thread)
  const label = (kind: string, id: string) =>
    kind === 'agent' ? (names.get(id) ?? id) : t('channel.you')

  return (
    <ul className="flex flex-col" data-channel-members-list="">
      {thread.members.map((member) => {
        const paused = Boolean(member.paused_at)
        const state = member.kind === 'agent' ? memberState(member.id, round, paused) : 'idle'
        return (
          <li
            key={member.id}
            data-member-row={member.id}
            data-member-state={member.kind === 'agent' ? state : undefined}
            className="flex items-center gap-2 rounded-md px-2 py-1.5 text-sm"
          >
            <span
              aria-hidden
              className={
                member.kind === 'agent'
                  ? 'size-1.5 shrink-0 rounded-full bg-muted-foreground/40'
                  : 'size-1.5 shrink-0 rounded-full bg-primary'
              }
            />
            <span className="min-w-0 flex-1 truncate">{label(member.kind, member.id)}</span>
            {member.kind === 'agent' ? (
              <span
                className={
                  state === 'paused'
                    ? 'shrink-0 rounded-full bg-rose-500/10 px-1.5 text-[10px] text-rose-600'
                    : state === 'replying'
                      ? 'shrink-0 rounded-full bg-amber-500/10 px-1.5 text-[10px] text-amber-700'
                      : state === 'unanswered'
                        ? 'shrink-0 rounded-full bg-amber-500/15 px-1.5 text-[10px] text-amber-800'
                        : 'shrink-0 rounded-full bg-muted px-1.5 text-[10px] text-muted-foreground'
                }
                data-member-state-label={state}
              >
                {t(`channel.state.${state}`, { defaultValue: state })}
              </span>
            ) : null}
            {member.kind === 'agent' ? (
              <button
                type="button"
                data-member-pause={paused ? 'on' : 'off'}
                disabled={busy}
                onClick={() => onTogglePause(member.id, !paused)}
                className="shrink-0 rounded px-1.5 text-[10px] text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-50"
              >
                {paused
                  ? t('channel.resume', { defaultValue: '恢复' })
                  : t('channel.pause', { defaultValue: '暂停' })}
              </button>
            ) : (
              <span className="shrink-0 text-[11px] text-muted-foreground">{t('channel.roleUser')}</span>
            )}
          </li>
        )
      })}
    </ul>
  )
}
