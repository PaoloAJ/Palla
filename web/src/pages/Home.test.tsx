import { render, screen, within } from '@testing-library/react'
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
  it('offers one Google button to sign in or make an account when signed out', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries')
    expect(await screen.findByRole('heading', { level: 1, name: 'Sign in or create your account' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Continue with Google' })).toHaveAttribute('href', '/auth/google')
    expect(screen.getByText(/if you're new, it makes your account/)).toBeInTheDocument()
  })

  it('says what happens next, in order', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries')
    const steps = within(await screen.findByRole('list', { name: 'What happens next' })).getAllByRole('heading')
    expect(steps.map((h) => h.textContent)).toEqual([
      'Choose your Google account',
      'Allow Google Drive',
      'Make your first gallery',
    ])
  })

  it('says what Palla can and cannot do in Drive, and links to the privacy policy', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries')
    const can = await screen.findByRole('list', { name: 'With your permission, Palla can' })
    expect(within(can).getByText('Open or delete only the files it added')).toBeInTheDocument()
    const cannot = screen.getByRole('list', { name: "Palla can't" })
    expect(within(cannot).getByText('See anything else in your Drive')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Privacy policy' })).toHaveAttribute('href', '/privacy')
  })

  it('tells clients they need no account', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries')
    expect(await screen.findByText(/You don't need an account/)).toBeInTheDocument()
  })

  it('explains what to do when Google Drive was left off', async () => {
    mockMe(401, { error: 'unauthenticated' })
    renderAt('/galleries?auth_error=drive_access_required')
    expect(await screen.findByRole('heading', { level: 1, name: 'Palla still needs Google Drive' })).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent(/You're not signed in yet/)
    expect(screen.getByText(/when Google shows a box for Drive, tick it/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Continue with Google' })).toHaveAttribute('href', '/auth/google')
    expect(screen.getByRole('list', { name: 'With your permission, Palla can' })).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: 'What happens next' })).toBeNull()
  })

  it('does not say you are signed out when Drive was left off while signed in', async () => {
    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries?auth_error=drive_access_required')
    expect(await screen.findByRole('heading', { name: 'Galleries' })).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('Palla needs access to Google Drive to store your photos.')
    expect(screen.queryByText(/not signed in/)).toBeNull()
  })

  it('shows the galleries when signed in', async () => {
    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries')
    expect(await screen.findByRole('heading', { name: 'Galleries' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Continue with Google' })).toBeNull()
  })

  it.each([
    ['access_denied', 'Sign-in was cancelled.'],
    ['no_refresh_token', "Google didn't grant offline access. Please try again."],
    ['sign_in_failed', 'Sign-in failed. Please try again.'],
    ['google_error', 'Google returned an error. Please try again.'],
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
    expect(screen.queryByRole('link', { name: 'Continue with Google' })).not.toBeInTheDocument()
  })

  it('puts the theme control in the app header, signed out and signed in', async () => {
    mockMe(401, { error: 'unauthenticated' })
    const out = renderAt('/galleries')
    await screen.findByRole('link', { name: 'Continue with Google' })
    expect(within(screen.getByRole('banner')).getByRole('button', { name: 'Dark' })).toBeInTheDocument()
    out.unmount()

    mockMe(200, { id: 'u1', email: 'photo@example.com', name: 'Photo' })
    renderAt('/galleries')
    await screen.findByRole('heading', { name: 'Galleries' })
    expect(within(screen.getByRole('banner')).getByRole('button', { name: 'Dark' })).toBeInTheDocument()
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
    await screen.findByRole('heading', { name: 'Galleries' })
    expect(screen.getByRole('link', { name: 'Palla' })).toHaveAttribute('href', '/')
  })
})
