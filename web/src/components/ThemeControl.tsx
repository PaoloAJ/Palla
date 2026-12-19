import { useState } from 'react'
import { setTheme, storedTheme, type Theme } from '../shared/theme'

function currentTheme(): Theme {
  const t = document.documentElement.dataset.theme
  return t === 'dark' || t === 'light' ? t : storedTheme()
}

export default function ThemeControl() {
  const [theme, setCurrent] = useState<Theme>(currentTheme)

  function choose(next: Theme) {
    setTheme(next)
    setCurrent(next)
  }

  return (
    <span className="theme-control">
      <button type="button" aria-pressed={theme === 'light'} onClick={() => choose('light')}>
        Light
      </button>
      {'/'}
      <button type="button" aria-pressed={theme === 'dark'} onClick={() => choose('dark')}>
        Dark
      </button>
    </span>
  )
}
