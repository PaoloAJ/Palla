import { beforeEach, expect, test } from 'vitest'
import { mountControls, mountThemeControl, mountViewControl } from './controls'

// The view cookie is scoped to /g, so the page has to be under it to read it back.
function clearViewCookie() {
  document.cookie = 'palla_view=; Path=/g; Max-Age=0'
}
const button = (c: HTMLElement, label: string) =>
  [...c.querySelectorAll('button')].find((b) => b.textContent === label) as HTMLButtonElement

beforeEach(() => {
  localStorage.clear()
  sessionStorage.clear()
  history.replaceState(null, '', '/g/abcdefghjkmn')
  clearViewCookie()
})

test('theme control switches data-theme and storage', () => {
  const root = document.createElement('html')
  root.dataset.theme = 'light'
  const c = document.createElement('div')
  mountThemeControl(c, root)
  expect(button(c, 'Light').getAttribute('aria-pressed')).toBe('true')
  button(c, 'Dark').click()
  expect(root.dataset.theme).toBe('dark')
  expect(localStorage.getItem('palla.theme')).toBe('dark')
  expect(button(c, 'Dark').getAttribute('aria-pressed')).toBe('true')
  expect(button(c, 'Light').getAttribute('aria-pressed')).toBe('false')
})

test('view control toggles reel and grid', () => {
  const root = document.createElement('html')
  const c = document.createElement('div')
  mountViewControl(c, root)
  expect(button(c, 'Grid').getAttribute('aria-pressed')).toBe('true')
  button(c, 'Reel').click()
  expect(root.dataset.view).toBe('reel')
  expect(button(c, 'Reel').getAttribute('aria-pressed')).toBe('true')
  button(c, 'Grid').click()
  expect(root.dataset.view).toBeUndefined()
  expect(button(c, 'Grid').getAttribute('aria-pressed')).toBe('true')
})

test('choosing reel writes the view cookie', () => {
  const root = document.createElement('html')
  const c = document.createElement('div')
  mountViewControl(c, root)
  button(c, 'Reel').click()
  expect(document.cookie).toContain('palla_view=reel')
  expect(sessionStorage.length).toBe(0)
})

test('choosing grid writes the view cookie', () => {
  const root = document.createElement('html')
  root.dataset.view = 'reel'
  const c = document.createElement('div')
  mountViewControl(c, root)
  button(c, 'Grid').click()
  expect(document.cookie).toContain('palla_view=grid')
  expect(document.cookie).not.toContain('palla_view=reel')
  expect(sessionStorage.length).toBe(0)
})

test('the view cookie lasts a year, is scoped to /g and gets Secure only on https', () => {
  const sets: string[] = []
  const doc = document.implementation.createHTMLDocument()
  Object.defineProperty(doc, 'cookie', { set: (v: string) => void sets.push(v), get: () => '' })
  const c = doc.createElement('div')
  mountViewControl(c, doc.documentElement)
  button(c, 'Reel').click()
  expect(sets[0]).toMatch(/^palla_view=reel; Path=\/g; Max-Age=31536000; SameSite=Lax(; Secure)?$/)
  expect(sets[0].endsWith('Secure')).toBe(location.protocol === 'https:')
})

test('view control starts pressed on Reel when the page is already a reel', () => {
  const root = document.createElement('html')
  root.dataset.view = 'reel'
  const c = document.createElement('div')
  mountViewControl(c, root)
  expect(button(c, 'Reel').getAttribute('aria-pressed')).toBe('true')
})

test('view control survives a browser that refuses cookies', () => {
  const doc = document.implementation.createHTMLDocument()
  Object.defineProperty(doc, 'cookie', {
    set: () => {
      throw new Error('denied')
    },
    get: () => '',
  })
  const c = doc.createElement('div')
  mountViewControl(c, doc.documentElement)
  expect(() => button(c, 'Reel').click()).not.toThrow()
  expect(doc.documentElement.dataset.view).toBe('reel')
})

test('mountControls keeps the favorites filter first', () => {
  const doc = document.implementation.createHTMLDocument()
  doc.body.innerHTML = '<div id="controls"><button type="button" class="fav-filter" hidden><span>0</span><span> favorites</span></button></div>'
  mountControls(doc)
  const c = doc.getElementById('controls') as HTMLElement
  expect(c.children).toHaveLength(3)
  expect(c.children[0].classList.contains('fav-filter')).toBe(true)
  expect(c.children[1].textContent).toBe('Grid/Reel')
  expect(c.children[2].textContent).toBe('Light/Dark')
})

test('mountControls fills #controls with both controls', () => {
  const doc = document.implementation.createHTMLDocument()
  doc.body.innerHTML = '<div id="controls"></div>'
  mountControls(doc)
  const c = doc.getElementById('controls') as HTMLElement
  expect(c.querySelectorAll('.theme-control')).toHaveLength(2)
  expect(button(c, 'Reel')).toBeTruthy()
  expect(button(c, 'Dark')).toBeTruthy()
  // Spacing comes from CSS, not a text node between the controls.
  expect([...c.childNodes].every((n) => n.nodeType === Node.ELEMENT_NODE)).toBe(true)
  // Built by the page's own document, not the global one.
  expect(button(c, 'Reel').ownerDocument).toBe(doc)
})

test('a phone keeps the view choice in the header and moves the theme to the footer', () => {
  const doc = document.implementation.createHTMLDocument()
  doc.body.innerHTML = '<div id="controls"></div><div id="footer-controls"></div>'
  const phone = Object.assign(new EventTarget(), { matches: true })
  Object.defineProperty(doc, 'defaultView', { value: { matchMedia: () => phone, location } })
  mountControls(doc)
  const header = doc.getElementById('controls') as HTMLElement
  const footer = doc.getElementById('footer-controls') as HTMLElement
  expect(button(header, 'Reel')).toBeTruthy()
  expect(button(header, 'Dark')).toBeFalsy()
  expect(button(footer, 'Dark')).toBeTruthy()
  // Turned sideways, there is room for it again.
  phone.matches = false
  phone.dispatchEvent(new Event('change'))
  expect(button(header, 'Dark')).toBeTruthy()
  expect(footer.children).toHaveLength(0)
})

test('mountControls does nothing on pages without #controls', () => {
  const doc = document.implementation.createHTMLDocument()
  doc.body.innerHTML = '<main>Locked</main>'
  expect(() => mountControls(doc)).not.toThrow()
  expect(doc.querySelector('button')).toBeNull()
})

const GRID_SIZES = '(min-width: 640px) 300px, 180px'
function photoRoot(view?: 'reel'): { root: HTMLElement; imgs: () => HTMLImageElement[] } {
  const root = document.createElement('html')
  if (view) root.dataset.view = view
  root.innerHTML =
    '<body><ul id="photos">' +
    [1, 2]
      .map(() => `<li><a><img sizes="${GRID_SIZES}" data-sizes="${GRID_SIZES}"></a></li>`)
      .join('') +
    '</ul></body>'
  return { root, imgs: () => [...root.querySelectorAll<HTMLImageElement>('#photos img')] }
}

test('a page that starts as a reel loads full-width images', () => {
  const { root, imgs } = photoRoot('reel')
  mountViewControl(document.createElement('div'), root)
  expect(imgs().map((i) => i.getAttribute('sizes'))).toEqual(['100vw', '100vw'])
})

test('a page that starts as a grid keeps the grid sizes', () => {
  const { root, imgs } = photoRoot()
  mountViewControl(document.createElement('div'), root)
  expect(imgs().map((i) => i.getAttribute('sizes'))).toEqual([GRID_SIZES, GRID_SIZES])
})

test('a grid page puts the grid sizes back on tiles served with reel sizes', () => {
  const { root, imgs } = photoRoot()
  imgs()[0].setAttribute('sizes', '(min-width: 640px) 300px, 100vw')
  mountViewControl(document.createElement('div'), root)
  expect(imgs().map((i) => i.getAttribute('sizes'))).toEqual([GRID_SIZES, GRID_SIZES])
})

test('switching views swaps image sizes', () => {
  const { root, imgs } = photoRoot()
  const c = document.createElement('div')
  mountViewControl(c, root)
  button(c, 'Reel').click()
  expect(imgs().map((i) => i.getAttribute('sizes'))).toEqual(['100vw', '100vw'])
  button(c, 'Grid').click()
  expect(imgs().map((i) => i.getAttribute('sizes'))).toEqual([GRID_SIZES, GRID_SIZES])
})
