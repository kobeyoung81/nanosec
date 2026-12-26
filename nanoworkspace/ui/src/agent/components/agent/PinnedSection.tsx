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
    <section className="mb-1 flex flex-col" data-object-section="pinned" data-pinned="">
      <div className="flex h-6 shrink-0 items-center gap-1.5 px-2 text-xs font-medium text-muted-foreground">
        <Pin className="h-3 w-3" />
        {t('agent.pinned')}
        <span className="ml-auto tabular-nums" data-pinned-count>
          {count}
        </span>
      </div>
      {/* The pins grow to whatever they need: the panel's own list is the only
          scroller, so a long pinned block pushes the rest of the sidebar down. */}
      <div data-pinned-body data-pinned-list="">
        {children}
      </div>
    </section>
  )
}
