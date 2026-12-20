import { expect, test, vi } from 'vitest'
import { setTheme, storedTheme } from './theme'

test('defaults to light with nothing stored', () => expect(storedTheme({ getItem: () => null })).toBe('light'))
test('reads dark', () => expect(storedTheme({ getItem: () => 'dark' })).toBe('dark'))
test('ignores junk', () => expect(storedTheme({ getItem: () => 'blue' })).toBe('light'))
test('survives throwing storage', () => {
  expect(storedTheme({ getItem: () => { throw new Error('denied') } })).toBe('light')
  const root = document.createElement('html')
  expect(() => setTheme('dark', root, { setItem: () => { throw new Error('denied') } })).not.toThrow()
  expect(root.dataset.theme).toBe('dark')
})
test('ignores prefers-color-scheme', () => {
  const matchMedia = vi.fn().mockReturnValue({ matches: true })
  vi.stubGlobal('matchMedia', matchMedia)
  try {
    expect(storedTheme({ getItem: () => null })).toBe('light')
    expect(matchMedia).not.toHaveBeenCalled()
  } finally {
    vi.unstubAllGlobals()
  }
})
