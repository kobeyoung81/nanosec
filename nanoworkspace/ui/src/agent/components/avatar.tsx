import { avatarHue, avatarSrc, type AvatarRef } from '../lib/avatar'
import { cn } from '../lib/utils'

// One identity portrait, one implementation: the transcript (24), the sidebar
// row (24) and the tab strip (16) differ only in size. The fallback is the same
// stable colour + initial everywhere, so an identity that has never picked an
// avatar still looks like itself on every surface.
export function IdentityAvatar({
  avatar,
  id,
  name,
  size = 24,
  className,
}: {
  avatar?: AvatarRef | null
  id: string
  name: string
  size?: number
  className?: string
}) {
  const src = avatarSrc(avatar)
  const style = { width: size, height: size, fontSize: Math.max(9, Math.round(size * 0.42)) }
  if (src) {
    return (
      <img
        data-identity-avatar=""
        src={src}
        alt=""
        aria-hidden
        className={cn('shrink-0 rounded-full object-cover', className)}
        style={style}
      />
    )
  }
  return (
    <span
      data-identity-avatar=""
      aria-hidden
      className={cn('flex shrink-0 items-center justify-center rounded-full font-semibold text-foreground/80', className)}
      style={{ ...style, backgroundColor: `hsl(${avatarHue(id)} 70% 86%)` }}
    >
      {name.slice(0, 1)}
    </span>
  )
}
