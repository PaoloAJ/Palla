import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import GalleryLayout from './GalleryLayout'
import GallerySettingsPage from './GallerySettingsPage'

const base = {
  id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 2,
  coverPhotoId: null as string | null, hasPassword: false, downloads: true, expiresAt: null as string | null, pickerCount: 0, lastPickAt: null, newPicks: false,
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
        <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route path="settings" element={<GallerySettingsPage />} />
        </Route>
        <Route path="/galleries" element={<p>home page</p>} />
      </Routes>
    </MemoryRouter>,
  )
  await screen.findByRole('heading', { name: 'Password' })
}

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
// The date field opens with this button when no date is set yet.
const openDate = () => press('Set a date')

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('GallerySettingsPage', () => {
  it('sets a password and shows the new state', async () => {
    const f = stub(base, { hasPassword: true })
    await renderPage()
    expect(screen.getByText('Anyone with the link can open it')).toBeInTheDocument()
    expect(screen.queryByLabelText('New password')).toBeNull()
    press('Add a password')
    expect(screen.queryByRole('button', { name: 'Remove password' })).toBeNull()
    expect(screen.getByLabelText('New password')).toHaveAccessibleDescription('4 to 128 characters.')
    expect(screen.getByText('4 to 128 characters.')).toHaveClass('muted')
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'secret1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))
    expect(await screen.findByText('Clients need it to open the link')).toBeInTheDocument()
    expect(screen.queryByLabelText('New password')).toBeNull()
    expect(patches(f)).toEqual([{ password: 'secret1' }])
  })

  it('removes the password', async () => {
    const f = stub({ ...base, hasPassword: true }, { hasPassword: false })
    await renderPage()
    press('Change the password')
    press('Remove password')
    expect(await screen.findByText('Anyone with the link can open it')).toBeInTheDocument()
    expect(patches(f)).toEqual([{ password: null }])
  })

  it('sends the start of the next day for the chosen date', async () => {
    const iso = new Date(2100, 0, 1).toISOString()
    const f = stub(base, { expiresAt: iso })
    await renderPage()
    openDate()
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2099-12-31' } })
    await waitFor(() => expect(patches(f)).toEqual([{ expiresAt: iso }]))
    await waitFor(() => expect(screen.getByLabelText('Last day')).toHaveValue('2099-12-31'))
  })

  it('sends nothing for a partly typed year, then saves the full date', async () => {
    const iso = new Date(2100, 0, 1).toISOString()
    const f = stub(base, { expiresAt: iso })
    await renderPage()
    openDate()
    const input = screen.getByLabelText('Last day')
    fireEvent.change(input, { target: { value: '0002-12-31' } })
    fireEvent.change(input, { target: { value: '0020-12-31' } })
    expect(input).toHaveValue('0020-12-31')
    expect(patches(f)).toEqual([])
    fireEvent.change(input, { target: { value: '2099-12-31' } })
    await waitFor(() => expect(patches(f)).toEqual([{ expiresAt: iso }]))
  })

  it('shows the day before a stored expiry and removes it', async () => {
    const f = stub({ ...base, expiresAt: new Date(2100, 0, 1).toISOString() }, { expiresAt: null })
    await renderPage()
    expect(screen.getByText('December 31, 2099')).toBeInTheDocument()
    press('Change the end date')
    expect(screen.getByLabelText('Last day')).toHaveValue('2099-12-31')
    press('Remove the end date')
    await waitFor(() => expect(screen.getByLabelText('Last day')).toHaveValue(''))
    expect(patches(f)).toEqual([{ expiresAt: null }])
  })

  it('turns downloads off and says so', async () => {
    const f = stub(base, { downloads: false })
    await renderPage()
    expect(screen.getByText('Clients can save the originals')).toBeInTheDocument()
    press('Turn off downloads')
    expect(await screen.findByText("Clients can't save the originals")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Turn on downloads' })).toBeInTheDocument()
    expect(patches(f)).toEqual([{ downloads: false }])
  })

  it('offers only ready photos as covers and sets the cover', async () => {
    const f = stub(base, { coverPhotoId: 'p2' })
    await renderPage()
    const change = screen.getByRole('button', { name: 'Change the cover' })
    // With none chosen, clients see the first photo.
    expect(change.querySelector('img')).toHaveAttribute('src', '/img/p1/s')
    fireEvent.click(change)
    const buttons = screen.getAllByRole('button', { name: /as cover$/ })
    expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual(['Use a.jpg as cover', 'Use b.jpg as cover'])
    fireEvent.click(buttons[1])
    await waitFor(() => expect(buttons[1]).toHaveAttribute('aria-pressed', 'true'))
    expect(buttons[0]).toHaveAttribute('aria-pressed', 'false')
    expect(change.querySelector('img')).toHaveAttribute('src', '/img/p2/s')
    expect(patches(f)).toEqual([{ coverPhotoId: 'p2' }])
  })

  it('deletes the gallery after confirming, then goes home', async () => {
    const f = stub()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Delete this gallery' }))
    expect(await screen.findByText('home page')).toBeInTheDocument()
    expect(confirm).toHaveBeenCalledWith('Delete this gallery? Its photos move to your Google Drive trash.')
    expect(f).toHaveBeenCalledWith('/api/galleries/g1', expect.objectContaining({ method: 'DELETE' }))
  })

  it('sends nothing when the delete is cancelled', async () => {
    const f = stub()
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Delete this gallery' }))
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
    press('Add a password')
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))
    expect(await screen.findByText('Check the values and try again.')).toBeInTheDocument()
  })

  it('shows Loading… first', async () => {
    stub()
    render(
      <MemoryRouter initialEntries={['/galleries/g1/settings']}>
        <Routes>
          <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route path="settings" element={<GallerySettingsPage />} />
        </Route>
        </Routes>
      </MemoryRouter>,
    )
    expect(screen.getByText('Loading…')).toBeInTheDocument()
    await screen.findByRole('heading', { name: 'Password' })
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  it('Set password is disabled until something is typed', async () => {
    const f = stub()
    await renderPage()
    press('Add a password')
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
          <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route path="settings" element={<GallerySettingsPage />} />
        </Route>
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByText("Couldn't load this gallery.")).toBeInTheDocument()
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  it('make a new link replaces the shown URL', async () => {
    const f = stub({ ...base, slug: 'oldslug12345' })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    expect(within(screen.getByRole('heading', { name: 'Link' }).parentElement!).getByRole('link', { name: /\/g\/oldslug12345/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Replace the link' }))
    expect(confirm).toHaveBeenCalledWith('The current link stops working right away. Make a new link?')
    expect((await screen.findAllByRole('link', { name: /\/g\/newslug12345/ }))[0]).toHaveAttribute('href', '/g/newslug12345')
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
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    const button = screen.getByRole('button', { name: 'Replace the link' })
    fireEvent.click(button)
    await waitFor(() => expect(button).toBeDisabled())
    fireEvent.click(button)
    expect(fetchMock.mock.calls.filter((c) => c[1]?.method === 'POST')).toHaveLength(1)
    finish(new Response(JSON.stringify({ ...base, slug: 'newslug12345' }), { status: 200 }))
    await waitFor(() => expect(button).toBeEnabled())
  })

  it('make a new link does nothing when cancelled', async () => {
    const f = stub({ ...base, slug: 'oldslug12345' })
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Replace the link' }))
    expect(f.mock.calls.filter((c) => c[1]?.method === 'POST')).toHaveLength(0)
    expect(within(screen.getByRole('heading', { name: 'Link' }).parentElement!).getByRole('link', { name: /\/g\/oldslug12345/ })).toBeInTheDocument()
  })

  it('shows the new link even if an earlier save answers after it', async () => {
    let finishPatch: (r: Response) => void = () => {}
    const gallery = { ...base, slug: 'oldslug12345' }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PATCH') return new Promise<Response>((resolve) => (finishPatch = resolve))
        if (init?.method === 'POST') return Promise.resolve(new Response(JSON.stringify({ ...gallery, slug: 'newslug12345' }), { status: 200 }))
        return Promise.resolve(new Response(JSON.stringify({ gallery, photos }), { status: 200 }))
      }),
    )
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    press('Turn off downloads')
    fireEvent.click(screen.getByRole('button', { name: 'Replace the link' }))
    expect((await screen.findAllByRole('link', { name: /\/g\/newslug12345/ }))[0]).toBeInTheDocument()
    finishPatch(new Response(JSON.stringify({ ...gallery, downloads: false }), { status: 200 }))
    await new Promise((r) => setTimeout(r, 20))
    expect(within(screen.getByRole('heading', { name: 'Link' }).parentElement!).getByRole('link', { name: /\/g\/newslug12345/ })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /oldslug12345/ })).not.toBeInTheDocument()
  })

  it('asks before saving a date in the past, and cancelling saves nothing', async () => {
    const f = stub()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    openDate()
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2020-01-01' } })
    expect(confirm).toHaveBeenCalledWith(
      'Clients will see Not found right away, and opening the gallery again later gives it a new link. Save this date?',
    )
    expect(patches(f)).toEqual([])
    expect(screen.getByLabelText('Last day')).toHaveValue('')
  })

  it('says the gallery stays open until midnight when today is picked', async () => {
    const f = stub()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    openDate()
    const input = screen.getByLabelText('Last day')
    fireEvent.change(input, { target: { value: input.getAttribute('min') } })
    expect(confirm).toHaveBeenCalledWith(
      'Clients will see Not found from midnight tonight, and opening the gallery again later gives it a new link. Save this date?',
    )
    expect(patches(f)).toEqual([])
  })

  it('saves a past date once confirmed', async () => {
    const f = stub()
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    openDate()
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2020-01-01' } })
    await waitFor(() => expect(patches(f)).toEqual([{ expiresAt: new Date(2020, 0, 2).toISOString() }]))
  })

  it('saves a future date without asking, and the date input has a minimum of today', async () => {
    const f = stub()
    const confirm = vi.spyOn(window, 'confirm')
    await renderPage()
    const now = new Date()
    const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`
    openDate()
    expect(screen.getByLabelText('Last day')).toHaveAttribute('min', today)
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2099-12-31' } })
    await waitFor(() => expect(patches(f)).toHaveLength(1))
    expect(confirm).not.toHaveBeenCalled()
  })

  it('says so when a save gives the gallery a new link', async () => {
    stub({ ...base, slug: 'oldslug12345' }, { slug: 'rotated12345', expiresAt: new Date(2100, 0, 1).toISOString() })
    await renderPage()
    expect(screen.queryByText('This gallery has a new link.')).not.toBeInTheDocument()
    openDate()
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2099-12-31' } })
    expect(await screen.findByText('This gallery has a new link.')).toBeInTheDocument()
    expect(within(screen.getByRole('heading', { name: 'Link' }).parentElement!).getByRole('link', { name: /\/g\/rotated12345/ })).toBeInTheDocument()
  })

  it('drops the new link notice after the next save', async () => {
    stub({ ...base, slug: 'oldslug12345' }, { slug: 'rotated12345' })
    await renderPage()
    openDate()
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2099-12-31' } })
    expect(await screen.findByText('This gallery has a new link.')).toBeInTheDocument()
    press('Turn off downloads')
    await waitFor(() => expect(screen.queryByText('This gallery has a new link.')).not.toBeInTheDocument())
  })

  it('drops the new link notice once another link is made', async () => {
    stub({ ...base, slug: 'oldslug12345' }, { slug: 'rotated12345' })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    openDate()
    fireEvent.change(screen.getByLabelText('Last day'), { target: { value: '2099-12-31' } })
    expect(await screen.findByText('This gallery has a new link.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Replace the link' }))
    expect((await screen.findAllByRole('link', { name: /\/g\/newslug12345/ }))[0]).toBeInTheDocument()
    expect(screen.queryByText('This gallery has a new link.')).not.toBeInTheDocument()
  })

  it('marks the shown link as expired', async () => {
    stub({ ...base, slug: 'oldslug12345', expiresAt: new Date(2020, 0, 1).toISOString(), pickerCount: 0, lastPickAt: null, newPicks: false })
    await renderPage()
    expect(screen.getByRole('heading', { name: 'Link' }).parentElement).toHaveTextContent('oldslug12345 (expired)')
    expect(screen.getByText('Closed after December 31, 2019')).toBeInTheDocument()
  })
})
