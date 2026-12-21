import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import GallerySettingsPage from './GallerySettingsPage'

const base = {
  id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 2,
  coverPhotoId: null as string | null, hasPassword: false, downloads: true, expiresAt: null as string | null,
}
const photos = [
  { id: 'p1', filename: 'a.jpg', width: 1, height: 1, takenAt: null, position: 1, status: 'ready' },
  { id: 'p2', filename: 'b.jpg', width: 1, height: 1, takenAt: null, position: 2, status: 'ready' },
  { id: 'p3', filename: 'c.jpg', width: 1, height: 1, takenAt: null, position: 3, status: 'missing' },
]

function stub(gallery = base, patched: Record<string, unknown> = {}) {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === 'PATCH') return new Response(JSON.stringify({ ...gallery, ...patched }), { status: 200 })
    if (init?.method === 'DELETE') return new Response(null, { status: 204 })
    if (init?.method === 'POST' && url.endsWith('/link')) return new Response(JSON.stringify({ ...gallery, slug: 'newslug12345' }), { status: 200 })
    return new Response(JSON.stringify({ gallery, photos }), { status: 200 })
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const patches = (f: ReturnType<typeof stub>) =>
  f.mock.calls.filter((c) => c[1]?.method === 'PATCH').map((c) => JSON.parse(c[1]!.body as string))

async function renderPage() {
  render(
    <MemoryRouter initialEntries={['/galleries/g1/settings']}>
      <Routes>
        <Route path="/galleries/:id/settings" element={<GallerySettingsPage />} />
        <Route path="/" element={<p>home page</p>} />
      </Routes>
    </MemoryRouter>,
  )
  await screen.findByLabelText('New password')
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('GallerySettingsPage', () => {
  it('sets a password and shows the new state', async () => {
    const f = stub(base, { hasPassword: true })
    await renderPage()
    expect(screen.getByText('No password.')).toBeInTheDocument()
    expect(screen.getByLabelText('New password')).toHaveAccessibleDescription('4 to 128 characters.')
    expect(screen.getByText('4 to 128 characters.')).toHaveClass('muted')
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'secret1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))
    expect(await screen.findByText('This gallery has a password.')).toBeInTheDocument()
    expect(patches(f)).toEqual([{ password: 'secret1' }])
  })

  it('removes the password', async () => {
    const f = stub({ ...base, hasPassword: true }, { hasPassword: false })
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Remove password' }))
    expect(await screen.findByText('No password.')).toBeInTheDocument()
    expect(patches(f)).toEqual([{ password: null }])
  })

  it('sends the start of the next day for the chosen date', async () => {
    const iso = new Date(2027, 0, 1).toISOString()
    const f = stub(base, { expiresAt: iso })
    await renderPage()
    fireEvent.change(screen.getByLabelText('Open until'), { target: { value: '2026-12-31' } })
    await waitFor(() => expect(patches(f)).toEqual([{ expiresAt: iso }]))
    await waitFor(() => expect(screen.getByLabelText('Open until')).toHaveValue('2026-12-31'))
  })

  it('sends nothing for a partly typed year, then saves the full date', async () => {
    const iso = new Date(2027, 0, 1).toISOString()
    const f = stub(base, { expiresAt: iso })
    await renderPage()
    const input = screen.getByLabelText('Open until')
    fireEvent.change(input, { target: { value: '0002-12-31' } })
    fireEvent.change(input, { target: { value: '0020-12-31' } })
    expect(input).toHaveValue('0020-12-31')
    expect(patches(f)).toEqual([])
    fireEvent.change(input, { target: { value: '2026-12-31' } })
    await waitFor(() => expect(patches(f)).toEqual([{ expiresAt: iso }]))
  })

  it('shows the day before a stored expiry and removes it', async () => {
    const f = stub({ ...base, expiresAt: new Date(2027, 0, 1).toISOString() }, { expiresAt: null })
    await renderPage()
    expect(screen.getByLabelText('Open until')).toHaveValue('2026-12-31')
    fireEvent.click(screen.getByRole('button', { name: 'Remove expiry' }))
    await waitFor(() => expect(screen.getByLabelText('Open until')).toHaveValue(''))
    expect(patches(f)).toEqual([{ expiresAt: null }])
  })

  it('unticks downloads', async () => {
    const f = stub(base, { downloads: false })
    await renderPage()
    const box = screen.getByLabelText('Let clients download photos')
    expect(box).toBeChecked()
    fireEvent.click(box)
    await waitFor(() => expect(box).not.toBeChecked())
    expect(patches(f)).toEqual([{ downloads: false }])
  })

  it('offers only ready photos as covers and sets the cover', async () => {
    const f = stub(base, { coverPhotoId: 'p2' })
    await renderPage()
    const buttons = screen.getAllByRole('button', { name: 'Use as cover' })
    expect(buttons).toHaveLength(2)
    fireEvent.click(buttons[1])
    await waitFor(() => expect(buttons[1]).toHaveAttribute('aria-pressed', 'true'))
    expect(buttons[0]).toHaveAttribute('aria-pressed', 'false')
    expect(patches(f)).toEqual([{ coverPhotoId: 'p2' }])
  })

  it('deletes the gallery after confirming, then goes home', async () => {
    const f = stub()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Delete gallery' }))
    expect(await screen.findByText('home page')).toBeInTheDocument()
    expect(confirm).toHaveBeenCalledWith('Delete this gallery? Its photos move to your Google Drive trash.')
    expect(f).toHaveBeenCalledWith('/api/galleries/g1', expect.objectContaining({ method: 'DELETE' }))
  })

  it('sends nothing when the delete is cancelled', async () => {
    const f = stub()
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Delete gallery' }))
    expect(f.mock.calls.filter((c) => c[1]?.method === 'DELETE')).toHaveLength(0)
  })

  it('says so when a save fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_u: string, init?: RequestInit) =>
        init?.method === 'PATCH'
          ? new Response(JSON.stringify({ error: 'invalid_request' }), { status: 400 })
          : new Response(JSON.stringify({ gallery: base, photos }), { status: 200 }),
      ),
    )
    await renderPage()
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))
    expect(await screen.findByText('Check the values and try again.')).toBeInTheDocument()
  })

  it('shows Loading… first', async () => {
    stub()
    render(
      <MemoryRouter initialEntries={['/galleries/g1/settings']}>
        <Routes>
          <Route path="/galleries/:id/settings" element={<GallerySettingsPage />} />
        </Routes>
      </MemoryRouter>,
    )
    expect(screen.getByText('Loading…')).toBeInTheDocument()
    await screen.findByLabelText('New password')
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  it('Set password is disabled until something is typed', async () => {
    const f = stub()
    await renderPage()
    const set = screen.getByRole('button', { name: 'Set password' })
    expect(set).toBeDisabled()
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'abcd' } })
    expect(set).toBeEnabled()
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: '' } })
    expect(set).toBeDisabled()
    expect(patches(f)).toHaveLength(0)
  })

  it('load failure shows the error', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'internal' }), { status: 500 })))
    render(
      <MemoryRouter initialEntries={['/galleries/g1/settings']}>
        <Routes>
          <Route path="/galleries/:id/settings" element={<GallerySettingsPage />} />
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByText("Couldn't load this gallery.")).toBeInTheDocument()
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  it('make a new link replaces the shown URL', async () => {
    const f = stub({ ...base, slug: 'oldslug12345' })
    await renderPage()
    expect(screen.getByText('The current link stops working right away.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /\/g\/oldslug12345/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Make a new link' }))
    expect(await screen.findByRole('link', { name: /\/g\/newslug12345/ })).toHaveAttribute('href', '/g/newslug12345')
    expect(screen.queryByRole('link', { name: /oldslug12345/ })).not.toBeInTheDocument()
    const post = f.mock.calls.find((c) => c[1]?.method === 'POST')!
    expect(post[0]).toBe('/api/galleries/g1/link')
  })

  it('make a new link is disabled while saving', async () => {
    let finish: (r: Response) => void = () => {}
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') return new Promise<Response>((resolve) => (finish = resolve))
      return Promise.resolve(new Response(JSON.stringify({ gallery: base, photos }), { status: 200 }))
    })
    vi.stubGlobal('fetch', fetchMock)
    await renderPage()
    const button = screen.getByRole('button', { name: 'Make a new link' })
    fireEvent.click(button)
    await waitFor(() => expect(button).toBeDisabled())
    fireEvent.click(button)
    expect(fetchMock.mock.calls.filter((c) => c[1]?.method === 'POST')).toHaveLength(1)
    finish(new Response(JSON.stringify({ ...base, slug: 'newslug12345' }), { status: 200 }))
    await waitFor(() => expect(button).toBeEnabled())
  })
})
