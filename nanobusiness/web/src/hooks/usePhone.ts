import { useEffect, useState } from 'react'

/**
 * True on a phone (<768px). Tablets keep the desktop console, so the boundary is
 * the shell's `md` breakpoint, not the workbench's single-panel one (1024).
 */
export function usePhone(): boolean {
  const query = '(max-width: 767px)'
  const [phone, setPhone] = useState(() => typeof window !== 'undefined' && window.matchMedia(query).matches)
  useEffect(() => {
    const mq = window.matchMedia(query)
    const onChange = () => setPhone(mq.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])
  return phone
}
