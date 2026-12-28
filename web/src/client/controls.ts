import { setTheme, storedTheme, type Theme } from '../shared/theme'

type Choice = { label: string; value: string }

// Two buttons separated by a slash, one of them aria-pressed. Shares the
// theme control's markup so the .theme-control styles apply.
function mountToggle(
  container: HTMLElement,
  choices: [Choice, Choice],
  current: () => string,
  choose: (value: string) => void,
): void {
  const doc = container.ownerDocument
  const span = doc.createElement('span')
  span.className = 'theme-control'
  const buttons = choices.map((c) => {
    const b = doc.createElement('button')
    b.type = 'button'
    b.textContent = c.label
    b.addEventListener('click', () => {
      choose(c.value)
      refresh()
    })
    return b
  })
  function refresh() {
    buttons.forEach((b, i) => b.setAttribute('aria-pressed', String(choices[i].value === current())))
  }
  span.append(buttons[0], '/', buttons[1])
  refresh()
  container.append(span)
}

export function mountThemeControl(container: HTMLElement, root: HTMLElement = document.documentElement): void {
  const current = (): Theme => {
    const t = root.dataset.theme
    return t === 'dark' || t === 'light' ? t : storedTheme()
  }
  mountToggle(
    container,
    [
      { label: 'Light', value: 'light' },
      { label: 'Dark', value: 'dark' },
    ],
    current,
    (v) => setTheme(v as Theme, root),
  )
}

// A reel shows each photo at full width, so its images ask for 100vw; the
// grid's sizes come from the server in data-sizes.
function applySizes(root: HTMLElement): void {
  const reel = root.dataset.view === 'reel'
  for (const img of root.querySelectorAll<HTMLImageElement>('#photos img[data-sizes]')) {
    img.sizes = reel ? '100vw' : (img.dataset.sizes as string)
  }
}

// The server reads this cookie to size the first photos for the chosen view.
function rememberView(doc: Document, view: string): void {
  try {
    const secure = doc.defaultView?.location.protocol === 'https:' ? '; Secure' : ''
    doc.cookie = `palla_view=${view}; Path=/g; Max-Age=31536000; SameSite=Lax${secure}`
  } catch {
    // cookies refused: the choice lasts for this visit only
  }
}

export function mountViewControl(container: HTMLElement, root: HTMLElement = document.documentElement): void {
  // The head script may already have made the page a reel.
  applySizes(root)
  mountToggle(
    container,
    [
      { label: 'Grid', value: 'grid' },
      { label: 'Reel', value: 'reel' },
    ],
    () => (root.dataset.view === 'reel' ? 'reel' : 'grid'),
    (v) => {
      if (v === 'reel') root.dataset.view = 'reel'
      else delete root.dataset.view
      applySizes(root)
      rememberView(root.ownerDocument, v)
    },
  )
}

// The server puts the favorites filter and Download all in #controls, and the
// layout and theme choices are appended after them. A phone keeps only what
// fits on one line up there, so the theme choice moves to the footer.
// Locked, expired and not-found pages load this script without a #controls
// slot; only the open gallery has one.
export function mountControls(doc: Document = document): void {
  const container = doc.getElementById('controls')
  if (!container) return
  const root = doc.documentElement
  mountViewControl(container, root)
  mountThemeControl(container, root)
  const theme = container.lastElementChild as HTMLElement
  const footer = doc.getElementById('footer-controls')
  const phone = doc.defaultView?.matchMedia?.('(max-width: 639px)')
  if (!footer || !phone) return
  const place = () => (phone.matches ? footer : container).append(theme)
  place()
  phone.addEventListener('change', place)
}
