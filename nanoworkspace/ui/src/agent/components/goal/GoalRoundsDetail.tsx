// The rounds a goal has run, as a short list under its bar (product §5.4).
//
// The bar is not the transcript: rounds belong to the goal, so they live with it
// instead of scrolling away with the conversation. Only the last three are shown
// by default — a 40-round goal would otherwise push the chat off the screen; the
// rest open in place rather than on another page.

import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { AgentToolEntry } from '../../hooks/useAgent'
import type { Goal } from '../../lib/goalApi'
import { GoalRoundCard, reportFor } from './GoalRoundCard'

const SHOWN = 3

type Round = NonNullable<Goal['rounds']>[number]

export function GoalRoundsDetail({
  rounds,
  messages,
}: {
  rounds: Round[]
  messages?: ReadonlyArray<{ role: string; kind?: string; tools?: AgentToolEntry[] }>
}) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  if (rounds.length === 0) {
    return <div className="text-muted-foreground">{t('goal.banner.noRounds', { defaultValue: '还没有轮次' })}</div>
  }
  const hidden = rounds.length - SHOWN
  const shown = all ? rounds : rounds.slice(-SHOWN)
  return (
    <div data-goal-rounds-detail>
      <ol className={all && hidden > 0 ? 'max-h-64 space-y-1 overflow-y-auto' : 'space-y-1'}>
        {shown.map((round) => (
          <GoalRoundCard key={`${round.n}-${round.at}`} round={round} entry={reportFor(messages ?? [], round.n)} />
        ))}
      </ol>
      {hidden > 0 ? (
        <button
          type="button"
          onClick={() => setAll((v) => !v)}
          aria-expanded={all}
          data-goal-rounds-more
          className="mt-1 text-[11px] text-primary"
        >
          {all
            ? t('goal.draft.collapse', { defaultValue: '收起' })
            : t('goal.rounds.more', { defaultValue: '查看全部 {{n}} 轮', n: rounds.length })}
        </button>
      ) : null}
    </div>
  )
}
