// Attachments carried by a user message: image thumbnails and an inline video
// player. Each item owns its blob URL through useWorkspaceMediaUrl, so the
// hook lives in the item component (one call per mounted row) and never in the
// media.map() callback.
//
// Only the single-agent chat passes agentId and variant 'chat'; a channel
// thread does not render attachments at all, which is why the variant check is
// structural instead of a hidden prop.

import type { ChatMediaItem } from '../../hooks/useAgent'
import { isImageMedia } from '../../lib/attachments'
import { useWorkspaceMediaUrl } from '../../lib/mediaUrl'

export function MessageMedia({
  agentId,
  media,
  variant = 'chat',
}: {
  agentId?: string | null
  media?: ChatMediaItem[]
  variant?: 'chat' | 'channel'
}) {
  if (variant !== 'chat' || !media || media.length === 0) {
    return null
  }
  return (
    <div className="flex flex-col gap-1.5">
      {media.map((item, index) => (
        <MessageMediaItem key={`${item.url}-${index}`} agentId={agentId} item={item} />
      ))}
    </div>
  )
}

// MessageMediaItem is a module-level component: the hook is called once at its
// top level, not inside the map above (design K-12).
export function MessageMediaItem({
  agentId,
  item,
}: {
  agentId?: string | null
  item: ChatMediaItem
}) {
  const url = useWorkspaceMediaUrl(agentId, item.url)
  if (isImageMedia(item)) {
    return url ? (
      <img data-message-image="" alt={item.filename} src={url} className="max-h-[240px] max-w-[240px] w-auto h-auto rounded-md border object-contain" />
    ) : null
  }
  return (
    <div className="flex flex-col gap-1" data-message-video-wrap="">
      {url ? (
        <video data-message-video="" controls preload="metadata" src={url} className="max-h-[240px] max-w-full rounded-md border" />
      ) : null}
      <span
        className="max-w-[240px] truncate text-xs text-muted-foreground"
        title={item.filename}
      >
        {item.filename}
      </span>
    </div>
  )
}
