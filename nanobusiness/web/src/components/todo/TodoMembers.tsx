import { useState } from 'react'
import type { ApiMember } from '../../lib/todoApi'

type Props = {
  members: ApiMember[]
  canManage: boolean
  busy?: boolean
  onAdd: (principal: string) => void
  onRemove: (principal: string) => void
  onTriage: (principal: string, on: boolean) => void
  t: (key: string, options?: Record<string, unknown>) => string
}

// Members are added by user id (no e-mail lookup, G-1) and the creator is listed
// first because the row is implicit in the data model.
export function TodoMembers({ members, canManage, busy, onAdd, onRemove, onTriage, t }: Props) {
  const [principal, setPrincipal] = useState('')
  return (
    <section className="space-y-3">
      {canManage ? (
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (!principal.trim()) return
            onAdd(principal.trim())
            setPrincipal('')
          }}
        >
          <input
            className="min-w-48 flex-1 rounded border border-border bg-background px-2 py-1.5 text-sm"
            placeholder={t('bu.todo.member.placeholder')}
            value={principal}
            onChange={(event) => setPrincipal(event.target.value)}
          />
          <button type="submit" disabled={busy} className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50">
            {t('bu.todo.member.add')}
          </button>
        </form>
      ) : null}
      <ul className="space-y-1">
        {members.map((member) => (
          <li key={member.principal} className="flex flex-wrap items-center gap-2 border-b border-border py-1 text-sm">
            <span className="font-medium">{member.principal}</span>
            <span className="rounded border border-border px-1 text-xs">{t(`bu.todo.role.${member.role}`)}</span>
            {canManage ? (
              <span className="ml-auto flex gap-2">
                <button
                  type="button"
                  className="rounded border border-border px-2 py-0.5 text-xs"
                  onClick={() => onTriage(member.principal, !member.is_triage)}
                >
                  {member.is_triage ? t('bu.todo.member.revokeTriage') : t('bu.todo.member.grantTriage')}
                </button>
                {!member.is_owner ? (
                  <button type="button" className="rounded border border-border px-2 py-0.5 text-xs" onClick={() => onRemove(member.principal)}>
                    {t('bu.todo.member.remove')}
                  </button>
                ) : null}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  )
}
