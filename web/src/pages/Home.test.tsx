import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Home from './Home'

function mockMe(status: number, body?: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) =>
      url === '/api/galleries'
        ? new Response(JSON.stringify({ galleries: [] }), { status: 200 })
        : new Response(body ? JSON.stringify(body) : null, { status }),
    ),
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
    renderAt('/galleries')
    const link = await screen.findByRole('link', { name: 'Sign in with Google' })
    expect(link).toHaveAttribute('href', '/auth/google')
  })

  it('says what Palla does and links to the privacy policy when signed out', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries')
    expect(await screen.findByText(/originals stay in your own Google Drive/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Privacy policy' })).toHaveAttribute('href', '/privacy')
  })

  it('shows the signed-in photographer', async () => {
    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries')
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
    renderAt(`/galleries?auth_error=${code}`)
    expect(await screen.findByText(message)).toBeInTheDocument()
  })

  it('falls back to a generic message for an unknown auth_error', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries?auth_error=something_new')
    expect(await screen.findByText('Sign-in failed. Please try again.')).toBeInTheDocument()
  })

  it('says so when the server is unreachable', async () => {
    mockMe(500)
    renderAt('/galleries')
    expect(await screen.findByText("Couldn't reach the server.")).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Sign in with Google' })).not.toBeInTheDocument()
  })

  it('signs out with a POST and shows the sign-in link again', async () => {
    const fetchMock = vi.fn(async (url: string) =>
      url === '/api/me'
        ? new Response(JSON.stringify({ id: 'u1', email: 'photo@example.com', name: 'Photo' }), { status: 200 })
        : url === '/api/galleries'
          ? new Response(JSON.stringify({ galleries: [] }), { status: 200 })
          : new Response(null, { status: 204 }),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderAt('/galleries')
    fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    expect(await screen.findByRole('link', { name: 'Sign in with Google' })).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith('/auth/logout', expect.objectContaining({ method: 'POST' }))
  })

  it('puts the theme control in the app header, signed out and signed in', async () => {
    mockMe(401, { error: 'unauthenticated' })
    const out = renderAt('/galleries')
    await screen.findByRole('link', { name: 'Sign in with Google' })
    expect(within(screen.getByRole('banner')).getByRole('button', { name: 'Dark' })).toBeInTheDocument()
    out.unmount()

    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries')
    await screen.findByText('Signed in as photo@example.com')
    expect(within(screen.getByRole('banner')).getByRole('button', { name: 'Dark' })).toBeInTheDocument()
  })

  it('stays signed in and says so when sign-out fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        url === '/api/me'
          ? new Response(JSON.stringify({ id: 'u1', email: 'photo@example.com', name: 'Photo' }), { status: 200 })
          : url === '/api/galleries'
            ? new Response(JSON.stringify({ galleries: [] }), { status: 200 })
            : new Response(null, { status: 500 }),
      ),
    )
    renderAt('/galleries')
    fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    expect(await screen.findByText("Couldn't sign out. Please try again.")).toBeInTheDocument()
    expect(screen.getByText('Signed in as photo@example.com')).toBeInTheDocument()
  })

  it('links to the account page when signed in', async () => {
    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries')
    const link = await screen.findByRole('link', { name: 'Account' })
    expect(link).toHaveAttribute('href', '/account')
    expect(within(screen.getByRole('banner')).getByRole('link', { name: 'Account' })).toBe(link)
  })

  it('links the wordmark to the landing page', async () => {
    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries')
    await screen.findByText('Signed in as photo@example.com')
    expect(screen.getByRole('link', { name: 'Palla' })).toHaveAttribute('href', '/')
  })
})
