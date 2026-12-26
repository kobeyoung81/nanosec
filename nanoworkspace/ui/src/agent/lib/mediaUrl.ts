// A blob URL for one attachment or message media item, alive only while the
// component that shows it is mounted.
//
// The workspace file API needs the signed-in request (lib/api.ts downloadFile),
// so an <img src> or <video src> cannot point at it directly: the bytes come
// back as a Blob and get an object URL. The URL is revoked on unmount or when
// the path changes, so a 50 MB video does not stay resident for the page's life
// and a row that leaves the virtual list gives its memory back (design T-17).

import { useEffect, useState } from 'react'

import { downloadFile } from './api'

export function useWorkspaceMediaUrl(
  agentId: string | null | undefined,
  path: string | undefined,
): string | null {
  const [url, setUrl] = useState<string | null>(null)

  useEffect(() => {
    setUrl(null)
    if (!agentId || !path) {
      return
    }
    let cancelled = false
    let objectUrl: string | null = null
    void (async () => {
      try {
        const blob = await downloadFile(agentId, path)
        if (cancelled) {
          return
        }
        objectUrl = URL.createObjectURL(blob)
        setUrl(objectUrl)
      } catch {
        // A missing or unreadable file leaves the slot empty; the opposite
        // would put a download error inside every bubble.
      }
    })()

    return () => {
      cancelled = true
      if (objectUrl) {
        URL.revokeObjectURL(objectUrl)
      }
    }
  }, [agentId, path])

  return url
}
