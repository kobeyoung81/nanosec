// One row of the sidebar's inline expansion: the agent's conversations, with
// "start a new one" first — clicking an agent opens a fresh conversation, so the
// first row is where the user lands. Below the first page, "show all" grows the
// same list in place instead of sending the user to another panel.

import { useTranslation } from 'react-i18next'
import { MessageSquarePlus, MoreHorizontal, Trash2 } from 'lucide-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import type { SessionSummary } from '../../lib/api'
import { inlineSessions } from '../../lib/agentPins'

export function InlineAgentSessions({
  rows,
  loading,
  activeKey,
  language,
  expandedAll,
  hasMore,
  deleteBusy,
  onOpen,
  onNew,
  onShowAll,
  onLoadMore,
  onDelete,
}: {
  rows: SessionSummary[]
  /** The agent's list is being fetched and has no rows to show yet. */
  loading: boolean
  /** Conversation key of the active tab, so the row it belongs to reads as open. */
  activeKey: string | null
  language: string
  /** "Show all" was used: every row loaded so far is on screen. */
  expandedAll: boolean
  /** The server has an older page this list has not fetched. */
  hasMore: boolean
  /** The conversation being deleted, if one is. */
  deleteBusy: string | null
  onOpen: (sessionId: string) => void
  onNew: () => void
  onShowAll: () => void
  onLoadMore: () => void
  onDelete: (sessionId: string) => void
}) {
  const { t } = useTranslation()
  const visible = expandedAll ? rows : inlineSessions(rows)

  return (
    <div
      className="mb-1 ml-7 mt-0.5 flex max-h-64 flex-col gap-0.5 overflow-y-auto border-l pl-2"
      data-inline-sessions
      data-inline-expanded={expandedAll ? 'all' : 'head'}
    >
      {/* Clicking the agent lands here, so this row is first, not last. */}
      <button
        type="button"
        onClick={onNew}
        data-inline-new=""
        className="flex min-w-0 items-center gap-2 rounded px-1.5 py-1 text-left text-xs text-muted-foreground hover:bg-accent hover:text-foreground"
      >
        <MessageSquarePlus className="h-3 w-3 shrink-0" />
        <span className="min-w-0 flex-1 truncate">{t('agent.newConversation')}</span>
      </button>

      {visible.map((session) => {
        const active = session.id === activeKey
        return (
          <div
            key={session.id}
            data-inline-session={session.id}
            className={
              active
                ? 'flex min-w-0 items-center gap-0.5 rounded bg-primary/10'
                : 'flex min-w-0 items-center gap-0.5 rounded'
            }
          >
            <button
              type="button"
              onClick={() => onOpen(session.id)}
              className={
                active
                  ? 'flex min-w-0 flex-1 items-center gap-2 px-1.5 py-1 text-left text-xs text-primary'
                  : 'flex min-w-0 flex-1 items-center gap-2 px-1.5 py-1 text-left text-xs text-muted-foreground hover:bg-accent hover:text-foreground'
              }
            >
              <span className="min-w-0 flex-1 truncate">
                {session.title || t('agent.newConversation')}
              </span>
              {session.awaiting_answer ? (
                <span
                  data-session-waiting=""
                  className="shrink-0 text-[11px] text-muted-foreground"
                >
                  {t('agent.question.waiting')}
                </span>
              ) : null}
              {(session.queued_messages ?? 0) > 0 ? (
                <span
                  data-session-queued=""
                  className="shrink-0 text-[11px] text-muted-foreground"
                >
                  {t('agent.question.queued', { count: session.queued_messages })}
                </span>
              ) : null}
              <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">
                {new Date(session.updated_at).toLocaleDateString(language)}
              </span>
            </button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button
                  type="button"
                  data-inline-session-menu=""
                  aria-label={t('agent.sessionActions')}
                  disabled={deleteBusy === session.id}
                  className="shrink-0 rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-50"
                >
                  <MoreHorizontal className="h-3.5 w-3.5" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem
                  data-inline-session-delete=""
                  onSelect={() => onDelete(session.id)}
                  className="text-destructive focus:text-destructive"
                >
                  <Trash2 className="mr-1.5 h-3.5 w-3.5" />
                  {t('agent.deleteSession')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        )
      })}

      {visible.length === 0 ? (
        <p className="px-1.5 py-1 text-xs text-muted-foreground">
          {loading ? t('common.loading') : t('agent.noSessions')}
        </p>
      ) : null}

      <div className="flex items-center gap-3 px-1.5 pt-0.5" data-inline-actions>
        {expandedAll ? (
          hasMore ? (
            <button
              type="button"
              onClick={onLoadMore}
              data-inline-load-more=""
              className="text-xs text-muted-foreground hover:text-foreground"
            >
              {t('agent.inlineSessions.loadMore')}
            </button>
          ) : null
        ) : (
          <button
            type="button"
            onClick={onShowAll}
            data-inline-show-all=""
            className="text-xs text-muted-foreground hover:text-foreground"
          >
            {t('agent.viewAllSessions')}
          </button>
        )}
      </div>
    </div>
  )
}
