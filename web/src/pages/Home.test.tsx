import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Home from './Home'

function mockMe(status: number, body?: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(body ? JSON.stringify(body) : null, { status })),
  )
}

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Home />
    </MemoryRouter>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('Home', () => {
  it('offers Google sign-in when signed out', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/')
    const link = await screen.findByRole('link', { name: 'Sign in with Google' })
    expect(link).toHaveAttribute('href', '/auth/google')
  })

  it('shows the signed-in photographer', async () => {
    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/')
    expect(await screen.findByText('Signed in as photo@example.com')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
  })

  it.each([
    ['access_denied', 'Sign-in was cancelled.'],
    ['no_refresh_token', "Google didn't grant offline access. Please try again."],
    ['sign_in_failed', 'Sign-in failed. Please try again.'],
    ['google_error', 'Google returned an error. Please try again.'],
    [
      'drive_access_required',
      'Palla needs access to Google Drive to store your photos. Please sign in again and allow Drive access.',
    ],
  ])('explains auth_error=%s', async (code, message) => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt(`/?auth_error=${code}`)
    expect(await screen.findByText(message)).toBeInTheDocument()
  })
})
