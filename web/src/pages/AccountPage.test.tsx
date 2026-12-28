import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AccountPage from './AccountPage'

function stub(deleteResponse: Response) {
  const f = vi.fn(async (_u: string, init?: RequestInit) =>
    init?.method === 'DELETE'
      ? deleteResponse
      : new Response(JSON.stringify({ id: 'u1', email: 'Photo@Example.com', name: 'Photo' }), { status: 200 }),
  )
  vi.stubGlobal('fetch', f)
  return f
}

async function renderPage() {
  render(
    <MemoryRouter initialEntries={['/account']}>
      <Routes>
        <Route path="/account" element={<AccountPage />} />
        <Route path="/galleries" element={<p>home page</p>} />
      </Routes>
    </MemoryRouter>,
  )
  await screen.findByText('Photo@Example.com')
}

afterEach(() => vi.unstubAllGlobals())

describe('AccountPage', () => {
  it('explains what deleting does', async () => {
    stub(new Response(null, { status: 204 }))
    await renderPage()
    expect(
      screen.getByText('Deleting your account removes your galleries from Palla. Your photos stay in your Google Drive.'),
    ).toBeInTheDocument()
  })

  it('shows how much storage is used', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(
      JSON.stringify({ id: 'u1', email: 'Photo@Example.com', name: 'Photo', storage: { used: 1.2e9, limit: 5e9 } }), { status: 200 },
    )))
    await renderPage()
    expect(screen.getByRole('heading', { name: 'Storage' })).toBeInTheDocument()
    expect(screen.getByText(/^1\.2 GB of 5 GB used\./)).toBeInTheDocument()
  })

  it('keeps the button disabled until the email matches, ignoring case and spaces', async () => {
    stub(new Response(null, { status: 204 }))
    await renderPage()
    const button = screen.getByRole('button', { name: 'Delete account' })
    const input = screen.getByLabelText('Type your email to confirm')
    expect(button).toBeDisabled()
    fireEvent.change(input, { target: { value: 'wrong@example.com' } })
    expect(button).toBeDisabled()
    fireEvent.change(input, { target: { value: ' photo@example.com ' } })
    expect(button).toBeEnabled()
  })

  it('deletes the account and goes home', async () => {
    const f = stub(new Response(null, { status: 204 }))
    await renderPage()
    fireEvent.change(screen.getByLabelText('Type your email to confirm'), { target: { value: 'photo@example.com' } })
    fireEvent.click(screen.getByRole('button', { name: 'Delete account' }))
    expect(await screen.findByText('home page')).toBeInTheDocument()
    const call = f.mock.calls.find((c) => c[1]?.method === 'DELETE')!
    expect(call[0]).toBe('/api/me')
    expect(JSON.parse(call[1]!.body as string)).toEqual({ confirm: 'photo@example.com' })
  })

  it('shows an error when the server rejects the confirmation', async () => {
    stub(new Response(JSON.stringify({ error: 'invalid_request' }), { status: 400 }))
    await renderPage()
    fireEvent.change(screen.getByLabelText('Type your email to confirm'), { target: { value: 'photo@example.com' } })
    fireEvent.click(screen.getByRole('button', { name: 'Delete account' }))
    expect(await screen.findByText('Check the values and try again.')).toBeInTheDocument()
  })

  function stubLogout(status: number) {
    const f = vi.fn(async (u: string, _init?: RequestInit) =>
      u === '/auth/logout'
        ? new Response(null, { status })
        : new Response(JSON.stringify({ id: 'u1', email: 'Photo@Example.com', name: 'Photo' }), { status: 200 }),
    )
    vi.stubGlobal('fetch', f)
    return f
  }

  it('signs out with a POST and leaves for the sign-in page', async () => {
    const f = stubLogout(204)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Sign out' }))
    expect(await screen.findByText('home page')).toBeInTheDocument()
    expect(f).toHaveBeenCalledWith('/auth/logout', expect.objectContaining({ method: 'POST' }))
  })

  it('stays and says so when sign-out fails', async () => {
    stubLogout(500)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Sign out' }))
    expect(await screen.findByText("Couldn't sign out. Please try again.")).toBeInTheDocument()
    expect(screen.getByText('Photo@Example.com')).toBeInTheDocument()
  })
})
