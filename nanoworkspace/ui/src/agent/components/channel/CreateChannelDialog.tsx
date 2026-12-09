// Creating a channel, from the sidebar's channel section.
//
// It used to live in a whole panel of its own. The panel is gone: the sidebar has
// listed channels since, so the only thing still missing there was the way to
// make one. The form is small enough to sit over the sidebar rather than take a
// panel slot on a phone.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Loader2, X } from 'lucide-react'

import { Button } from '../ui/button'
import { createThread } from '../../lib/threads'
import type { Agent } from '../../lib/agentApi'

export function CreateChannelDialog({
  open,
  agents,
  onClose,
  onCreated,
}: {
  open: boolean
  agents: Agent[]
  onClose: () => void
  onCreated: (threadID: string) => void
}) {
  const { t } = useTranslation()
  const [title, setTitle] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  if (!open) return null

  const submit = async () => {
    const name = title.trim()
    if (!name || picked.length === 0 || busy) return
    setBusy(true)
    setError(null)
    try {
      const thread = await createThread({ title: name, memberIDs: picked })
      setTitle('')
      setPicked([])
      onCreated(thread.id)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="absolute inset-0 z-20 flex items-start justify-center bg-background/70 p-3" data-channel-create="">
      <div className="w-full max-w-72 rounded-lg border bg-card p-3 shadow-lg">
        <div className="mb-2 flex items-center gap-2">
          <span className="text-sm font-medium">{t('channel.create')}</span>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="ml-auto flex size-6 items-center justify-center rounded text-muted-foreground hover:bg-accent"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
        <input
          value={title}
          onChange={(event) => setTitle(event.target.value)}
          placeholder={t('channel.titlePlaceholder')}
          data-channel-title=""
          className="mb-2 h-8 w-full rounded-md border bg-background px-2 text-sm outline-none focus-visible:ring-1 focus-visible:ring-ring"
        />
        <div className="mb-2 max-h-40 space-y-1 overflow-y-auto">
          {agents.map((agent) => {
            const checked = picked.includes(agent.id)
            return (
              <label key={agent.id} className="flex items-center gap-2 text-xs">
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={() =>
                    setPicked((list) => (checked ? list.filter((id) => id !== agent.id) : [...list, agent.id]))
                  }
                />
                <span className="truncate">{agent.display_name || agent.id}</span>
              </label>
            )
          })}
        </div>
        {error ? <p className="mb-2 text-xs text-destructive">{error}</p> : null}
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            className="h-7"
            onClick={() => void submit()}
            disabled={busy || !title.trim() || picked.length === 0}
          >
            {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
            {t('channel.createConfirm')}
          </Button>
          <span className="text-[11px] text-muted-foreground">{t('channel.picked', { count: picked.length })}</span>
        </div>
      </div>
    </div>
  )
}
