// A panel that shows live work has to notice a change made somewhere else (an
// agent submitting, another tab acknowledging). Three seconds is fast enough to feel
// live and cheap enough to leave running; a hidden tab does not poll at all.
import { useEffect } from 'react'

export function useVisiblePoll(reload: () => void, ms = 3000): void {
  useEffect(() => {
    const id = window.setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) return
      reload()
    }, ms)
    return () => window.clearInterval(id)
  }, [reload, ms])
}
