// The sidebar's first section: the agents the user pinned, in pin order. It sits
// above the groups because it is a cross-group shortlist, not a container: a
// pinned agent leaves its group while it is pinned (see withoutPinned), so the
// sidebar never shows the same object twice.

import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Pin } from 'lucide-react'

export function PinnedSection({ count, children }: { count: number; children: ReactNode }) {
  const { t } = useTranslation()

  return (
    <section className="mb-1 flex max-h-[40%] flex-col" data-object-section="pinned" data-pinned="">
      <div className="flex h-6 shrink-0 items-center gap-1.5 px-2 text-xs font-medium text-muted-foreground">
        <Pin className="h-3 w-3" />
        {t('agent.pinned')}
        <span className="ml-auto tabular-nums" data-pinned-count>
          {count}
        </span>
      </div>
      {/* Ten pins must not push the groups off the pane. The cap has to sit on the
          section: a percentage max-height on the body would resolve against the
          section's auto height and do nothing (measured: 312px of 328px). */}
      <div className="min-h-0 flex-1 overflow-y-auto" data-pinned-body data-pinned-list="">
        {children}
      </div>
    </section>
  )
}
