import { useSyncExternalStore } from 'react'

const query = () => window.matchMedia?.('(max-width: 639px)')

function subscribe(changed: () => void) {
  const m = query()
  m?.addEventListener('change', changed)
  return () => m?.removeEventListener('change', changed)
}

// True on screens as narrow as a phone's, the same width the styles use.
export const usePhone = () => useSyncExternalStore(subscribe, () => query()?.matches ?? false)
