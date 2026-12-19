export type Theme = 'light' | 'dark'

export const THEME_KEY = 'palla.theme'

export function storedTheme(storage?: Pick<Storage, 'getItem'>): Theme {
  try {
    const s = storage ?? globalThis.localStorage
    return s.getItem(THEME_KEY) === 'dark' ? 'dark' : 'light'
  } catch {
    return 'light'
  }
}

export function setTheme(
  theme: Theme,
  root: HTMLElement = document.documentElement,
  storage?: Pick<Storage, 'setItem'>,
): void {
  root.dataset.theme = theme
  try {
    const s = storage ?? globalThis.localStorage
    s.setItem(THEME_KEY, theme)
  } catch {
    // storage unavailable: the choice lasts for this visit only
  }
}
