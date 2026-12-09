// The channel's topics, one click from the header.
//
// A channel is a space; topics are its conversations. The sidebar shows the
// newest one, and this drawer is how a reader reaches the others (or starts a
// new one). Closing is the only lifecycle: a closed topic takes no messages, and
// work continues in a new topic.
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown, List, Loader2 } from 'lucide-react'

import { Button } from '../ui/button'
import { useNavigate } from '../../router'
import { closeTopic, createTopic, listTopics, type TopicRow } from '../../lib/threads'

export function TopicSwitcher({ channelID, current }: { channelID?: string; current: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [rows, setRows] = useState<TopicRow[]>([])
  const [loading, setLoading] = useState(false)
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const rootRef = useRef<HTMLDivElement | null>(null)

  const load = useCallback(() => {
    if (!channelID) {
      return
    }
    setLoading(true)
    listTopics(channelID)
      .then(setRows)
      .catch(() => setRows([]))
      .finally(() => setLoading(false))
  }, [channelID])

  useEffect(() => {
    if (open) {
      load()
    }
  }, [open, load])

  // A click outside or Escape closes the drawer; the rows inside must not.
  useEffect(() => {
    if (!open) {
      return
    }
    const onDown = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false)
      }
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  if (!channelID) {
    return null
  }

  const create = async () => {
    if (!title.trim() || busy) {
      return
    }
    setBusy(true)
    try {
      const id = await createTopic(channelID, title.trim())
      setTitle('')
      setOpen(false)
      if (id) {
        navigate(`/agent?thread=${encodeURIComponent(id)}`)
      }
    } finally {
      setBusy(false)
    }
  }

  const close = async (topicID: string) => {
    if (busy) {
      return
    }
    setBusy(true)
    try {
      await closeTopic(topicID)
      load()
      if (topicID === current) {
        const next = rows.find((row) => row.id !== topicID && row.state !== 'closed')
        navigate(next ? `/agent?thread=${encodeURIComponent(next.id)}` : '/agent')
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="relative" ref={rootRef}>
      <Button
        variant={open ? 'secondary' : 'ghost'}
        size="sm"
        className="h-7 gap-1.5"
        onClick={() => setOpen((value) => !value)}
        aria-expanded={open}
        data-topics-trigger=""
      >
        <List className="h-3.5 w-3.5" />
        {t('channel.topics', { defaultValue: '话题' })}
        <ChevronDown className="h-3 w-3" />
      </Button>
      {open ? (
        <div
          data-topics-panel=""
          className="absolute right-0 top-full z-40 mt-1 w-[min(24rem,calc(100vw-1.5rem))] rounded-md border bg-popover p-2 text-xs shadow-md"
        >
          {loading ? (
            <p className="flex items-center gap-2 px-1 py-1 text-muted-foreground">
              <Loader2 className="h-3 w-3 animate-spin" />
              {t('common.loading')}
            </p>
          ) : null}
          <ul className="max-h-64 overflow-y-auto">
            {rows.map((row) => (
              <li
                key={row.id}
                data-topic-row={row.id}
                data-topic-current={row.id === current ? '1' : undefined}
                data-topic-state={row.state}
                className="flex items-center gap-2 rounded px-1 py-1"
              >
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false)
                    navigate(`/agent?thread=${encodeURIComponent(row.id)}`)
                  }}
                  className="min-w-0 flex-1 truncate text-left hover:text-foreground"
                >
                  {row.title || t('channel.untitled')}
                </button>
                {row.state && row.state !== 'open' ? (
                  <span className="shrink-0 text-[10px] text-muted-foreground">
                    {t('channel.closed', { defaultValue: '已关闭' })}
                  </span>
                ) : (
                  <button
                    type="button"
                    data-topic-close=""
                    onClick={() => void close(row.id)}
                    className="shrink-0 rounded px-1 text-[10px] text-muted-foreground hover:bg-accent hover:text-foreground"
                  >
                    {t('channel.close', { defaultValue: '关闭' })}
                  </button>
                )}
              </li>
            ))}
          </ul>
          <div className="mt-2 flex items-center gap-1 border-t pt-2">
            <input
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  void create()
                }
              }}
              placeholder={t('channel.newTopic', { defaultValue: '新话题' })}
              data-topic-title=""
              className="min-w-0 flex-1 rounded border bg-background px-2 py-1 text-xs"
            />
            <Button size="sm" data-topic-create="" disabled={!title.trim() || busy} onClick={() => void create()}>
              {t('channel.create')}
            </Button>
          </div>
        </div>
      ) : null}
    </div>
  )
}
