import { beforeEach, expect, test } from 'vitest'
import { mountControls, mountThemeControl, mountViewControl, VIEW_KEY } from './controls'

function memoryStorage() {
  const m = new Map<string, string>()
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) }
}
const button = (c: HTMLElement, label: string) =>
  [...c.querySelectorAll('button')].find((b) => b.textContent === label) as HTMLButtonElement

beforeEach(() => localStorage.clear())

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

test('view control toggles reel and remembers it', () => {
  const root = document.createElement('html')
  const storage = memoryStorage()
  const c = document.createElement('div')
  mountViewControl(c, root, storage)
  expect(VIEW_KEY).toBe('palla.view')
  expect(button(c, 'Grid').getAttribute('aria-pressed')).toBe('true')
  button(c, 'Reel').click()
  expect(root.dataset.view).toBe('reel')
  expect(storage.getItem('palla.view')).toBe('reel')
  expect(button(c, 'Reel').getAttribute('aria-pressed')).toBe('true')
  button(c, 'Grid').click()
  expect(root.dataset.view).toBeUndefined()
  expect(storage.getItem('palla.view')).toBe('grid')
  expect(button(c, 'Grid').getAttribute('aria-pressed')).toBe('true')
})

test('view control starts pressed on Reel when the page is already a reel', () => {
  const root = document.createElement('html')
  root.dataset.view = 'reel'
  const c = document.createElement('div')
  mountViewControl(c, root, memoryStorage())
  expect(button(c, 'Reel').getAttribute('aria-pressed')).toBe('true')
})

test('view control survives throwing storage', () => {
  const root = document.createElement('html')
  const c = document.createElement('div')
  mountViewControl(c, root, { getItem: () => null, setItem: () => { throw new Error('denied') } })
  expect(() => button(c, 'Reel').click()).not.toThrow()
  expect(root.dataset.view).toBe('reel')
})

test('mountControls fills #controls with both controls', () => {
  const doc = document.implementation.createHTMLDocument()
  doc.body.innerHTML = '<div id="controls"></div>'
  mountControls(doc)
  const c = doc.getElementById('controls') as HTMLElement
  expect(c.querySelectorAll('.theme-control')).toHaveLength(2)
  expect(button(c, 'Reel')).toBeTruthy()
  expect(button(c, 'Dark')).toBeTruthy()
})

test('mountControls does nothing on pages without #controls', () => {
  const doc = document.implementation.createHTMLDocument()
  doc.body.innerHTML = '<main>Locked</main>'
  expect(() => mountControls(doc)).not.toThrow()
  expect(doc.querySelector('button')).toBeNull()
})
