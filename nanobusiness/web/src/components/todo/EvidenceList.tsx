import type { ApiEvidence } from '../../lib/todoApi'
import { evidenceHref } from '../../lib/todoEvidence'

type Props = {
  evidence: ApiEvidence[]
  t: (key: string, options?: Record<string, unknown>) => string
}

// A web address becomes a link (and only http/https: the validator is in
// todoEvidence); an asset reference stays readable text.
export function EvidenceList({ evidence, t }: Props) {
  if (evidence.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('bu.todo.evidence.none')}</p>
  }
  return (
    <ul className="space-y-1 text-sm">
      {evidence.map((ev, index) => {
        const href = evidenceHref(ev.ref)
        return (
          <li key={`${ev.ref}-${index}`} className="flex flex-wrap items-baseline gap-2">
            <span className="rounded border border-border px-1 text-xs">{ev.kind || t('bu.todo.evidence.link')}</span>
            {href ? (
              <a className="text-primary underline" href={href} target="_blank" rel="noreferrer noopener">
                {ev.ref}
              </a>
            ) : (
              <span className="break-all">{ev.ref}</span>
            )}
            {ev.note ? <span className="text-muted-foreground">{ev.note}</span> : null}
          </li>
        )
      })}
    </ul>
  )
}
