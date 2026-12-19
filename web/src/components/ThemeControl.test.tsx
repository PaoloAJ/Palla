import { fireEvent, render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'
import ThemeControl from './ThemeControl'

test('switches and persists', () => {
  localStorage.clear()
  document.documentElement.dataset.theme = 'light'
  render(<ThemeControl />)
  expect(screen.getByRole('button', { name: 'Light' })).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByRole('button', { name: 'Dark' }))
  expect(document.documentElement.dataset.theme).toBe('dark')
  expect(localStorage.getItem('palla.theme')).toBe('dark')
  expect(screen.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true')
})
