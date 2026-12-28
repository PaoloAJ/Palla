import { fireEvent, render, screen, within } from '@testing-library/react'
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

  const gallery = (n: number) => ({ id: `g${n}`, title: `Shoot ${n}`, used: (10 - n) * 1e8 })

  function stubStorage(storage: object) {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(
      JSON.stringify({ id: 'u1', email: 'Photo@Example.com', name: 'Photo', storage }), { status: 200 },
    )))
  }

  const width = (el: Element | null) => (el as HTMLElement).style.width

  it('shows how much of the storage limit is used', async () => {
    stubStorage({ used: 1.25e9, limit: 5e9, galleries: [gallery(1)] })
    await renderPage()
    expect(screen.getByRole('heading', { name: 'Storage' })).toBeInTheDocument()
    expect(screen.getByText(/^1\.3 GB of 5 GB used, with room for about 3,000 more photos\./)).toBeInTheDocument()
    expect(width(document.querySelector('.storage-total > div'))).toBe('25%')
  })

  it('keeps the bar inside its track when more than the limit is used', async () => {
    stubStorage({ used: 6e9, limit: 5e9, galleries: [] })
    await renderPage()
    expect(width(document.querySelector('.storage-total > div'))).toBe('100%')
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
  })

  it('has no bar to fill without a limit, only the galleries', async () => {
    stubStorage({ used: 1.7e9, limit: 0, galleries: [gallery(1), gallery(2)] })
    await renderPage()
    expect(screen.getByText(/^1\.7 GB used\. Your account has no limit\./)).toBeInTheDocument()
    expect(document.querySelector('.storage-total')).toBeNull()
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
  })

  it('links each gallery, with a bar measured against the largest', async () => {
    stubStorage({ used: 1.3e9, limit: 5e9, galleries: [{ id: 'a', title: 'Harbor', used: 8e8 }, { id: 'b', title: 'Park', used: 2e8 }] })
    await renderPage()
    const [first, second] = screen.getAllByRole('listitem')
    expect(within(second).getByRole('link', { name: 'Park' })).toHaveAttribute('href', '/galleries/b')
    expect(second).toHaveTextContent('200 MB')
    expect(width(first.querySelector('.storage-bar > div'))).toBe('100%')
    expect(width(second.querySelector('.storage-bar > div'))).toBe('25%')
  })

  it('lists the five largest until asked for all', async () => {
    stubStorage({ used: 3e9, limit: 5e9, galleries: [1, 2, 3, 4, 5, 6, 7].map(gallery) })
    await renderPage()
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
    fireEvent.click(screen.getByRole('button', { name: 'Show all 7 galleries' }))
    expect(screen.getAllByRole('listitem')).toHaveLength(7)
    fireEvent.click(screen.getByRole('button', { name: 'Show fewer' }))
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
  })

  it('has nothing to expand with five galleries', async () => {
    stubStorage({ used: 3e9, limit: 5e9, galleries: [1, 2, 3, 4, 5].map(gallery) })
    await renderPage()
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
    expect(screen.queryByRole('button', { name: /^Show/ })).not.toBeInTheDocument()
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
