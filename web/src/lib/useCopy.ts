import { useEffect, useRef, useState } from 'react'
import { copyText } from './clipboard'

// Copies text and remembers for a moment how it went. key says which of
// several copy buttons was pressed.
export function useCopy() {
  const [result, setResult] = useState<{ key: string; ok: boolean } | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  function copy(key: string, text: string) {
    const show = (ok: boolean) => {
      setResult({ key, ok })
      clearTimeout(timer.current)
      timer.current = setTimeout(() => setResult(null), ok ? 2000 : 6000)
    }
    copyText(text).then(
      () => show(true),
      () => show(false),
    )
  }
  return {
    copy,
    copied: (key: string) => result?.key === key && result.ok,
    copyFailed: (key: string) => result?.key === key && !result.ok,
  }
}
