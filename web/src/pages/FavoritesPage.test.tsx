import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import FavoritesPage from './FavoritesPage'
import GalleryLayout from './GalleryLayout'

const photos = ['p1', 'p2', 'p3'].map((id, i) => ({
  id, filename: `IMG_${i + 1}.JPG`, width: 3000, height: i === 1 ? 4500 : 2000, takenAt: null, position: i + 1, status: 'ready',
}))

function stub(visitors: unknown[], lastPickAt: string | null = '2026-12-03T00:00:00Z') {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) =>
      url === '/api/galleries/g1/favorites'
        ? new Response(JSON.stringify({ visitors, lastPickAt }), { status: 200 })
        : new Response(
            JSON.stringify({
              gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null, newPicks: false },
              photos,
            }),
            { status: 200 },
          ),
    ),
  )
}

function renderPage() {
  render(
    <MemoryRouter initialEntries={['/galleries/g1/favorites']}>
      <Routes>
        <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route path="favorites" element={<FavoritesPage />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'clipboard')
  localStorage.clear()
})

describe('FavoritesPage', () => {
  it('says so when nobody has picked favorites', async () => {
    stub([])
    renderPage()
    expect(await screen.findByText(/^No favorites yet\./)).toBeInTheDocument()
  })

  it('lists each visitor with their photos and copies the filenames', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    stub([
      { email: 'a@x.com', since: '2026-12-01T00:00:00Z', photos: [{ id: 'p1', filename: 'IMG_1.JPG' }, { id: 'p3', filename: 'IMG_3.JPG' }] },
      { email: 'b@x.com', since: '2026-12-02T00:00:00Z', photos: [{ id: 'p2', filename: 'IMG_2.JPG' }] },
    ])
    renderPage()
    expect(await screen.findByText('a@x.com')).toBeInTheDocument()
    expect(screen.getByText('2 photos')).toBeInTheDocument()
    expect(screen.getByText('1 photo')).toBeInTheDocument()
    expect(screen.getByText('IMG_3')).toBeInTheDocument()
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(screen.getAllByRole('button', { name: 'Copy filenames' })[0])
    })
    expect(writeText).toHaveBeenCalledWith('IMG_1, IMG_3')
    expect(screen.getByText('Copied')).toBeInTheDocument()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(screen.queryByText('Copied')).not.toBeInTheDocument()
  })

  it('says so when copying fails', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('denied'))
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    stub([{ email: 'a@x.com', since: '2026-12-01T00:00:00Z', photos: [{ id: 'p1', filename: 'IMG_1.JPG' }] }])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Copy filenames' }))
    expect(await screen.findByText("Couldn't copy. Select the filenames and copy them by hand.")).toBeInTheDocument()
    expect(screen.queryByText('Copied')).not.toBeInTheDocument()
  })

  it('shows Loading… first', async () => {
    stub([])
    renderPage()
    expect(screen.getByText('Loading…')).toBeInTheDocument()
    expect(await screen.findByText(/^No favorites yet\./)).toBeInTheDocument()
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  it('load failure shows the error', async () => {
    stub([])
    const ok = fetch
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        url.endsWith('/favorites') ? new Response(JSON.stringify({ error: 'internal' }), { status: 500 }) : ok(url),
      ),
    )
    renderPage()
    expect(await screen.findByText("Couldn't load favorites.")).toBeInTheDocument()
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  const pick = (n: number) => ({ id: `p${n}`, filename: `IMG_${n}.JPG` })

  it('shows each picked photo in its own shape', async () => {
    stub([{ email: 'a@x.com', since: '2026-12-01T00:00:00Z', photos: [pick(2)] }])
    renderPage()
    const tile = (await screen.findByText('IMG_2')).closest('li')!
    expect(tile.querySelector('img')).toHaveAttribute('src', '/img/p2/s')
    expect(tile.querySelector('img')).toHaveAttribute('srcset', '/img/p2/s 267w, /img/p2/t 533w, /img/p2/m 1067w')
    expect(tile).toHaveStyle({ '--r': String(3000 / 4500) })
  })

  it('marks photos more than one person picked', async () => {
    stub([
      { email: 'ana@x.com', since: '2026-12-01T00:00:00Z', photos: [pick(1), pick(2), pick(3)] },
      { email: 'marcus@x.com', since: '2026-12-02T00:00:00Z', photos: [pick(2), pick(3)] },
      { email: 'lee@x.com', since: '2026-12-03T00:00:00Z', photos: [pick(3)] },
    ])
    renderPage()
    const ana = within((await screen.findByText('ana@x.com')).closest('section')!)
    expect(ana.getByText('IMG_1').closest('li')).not.toHaveTextContent('too')
    expect(ana.getByText('IMG_2').closest('li')).toHaveTextContent('marcus too')
    expect(ana.getByText('IMG_3').closest('li')).toHaveTextContent('2 others too')
  })

  it('names people by their whole email when the start of it is the same', async () => {
    stub([
      { email: 'info@one.com', since: '2026-12-01T00:00:00Z', photos: [pick(1)] },
      { email: 'info@two.com', since: '2026-12-02T00:00:00Z', photos: [pick(1)] },
    ])
    renderPage()
    expect(await screen.findByText('info@two.com too')).toBeInTheDocument()
  })

  it("copies everyone's picks once each, in gallery order", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    stub([
      { email: 'a@x.com', since: '2026-12-01T00:00:00Z', photos: [pick(2), pick(3)] },
      { email: 'b@x.com', since: '2026-12-02T00:00:00Z', photos: [pick(1), pick(2)] },
    ])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Copy all 3 filenames' }))
    expect(await screen.findByRole('button', { name: 'Copied' })).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith('IMG_1, IMG_2, IMG_3')
  })

  it('tells the server which picks have been seen', async () => {
    stub([{ email: 'a@x.com', since: '2026-12-01T00:00:00Z', photos: [pick(1)] }])
    renderPage()
    await screen.findByText('a@x.com')
    expect(fetch).toHaveBeenCalledWith(
      '/api/galleries/g1/favorites/seen',
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ lastPickAt: '2026-12-03T00:00:00Z' }) }),
    )
  })

  it('has nothing to tell the server while nobody has picked', async () => {
    stub([], null)
    renderPage()
    await screen.findByText(/^No favorites yet\./)
    expect(fetch).not.toHaveBeenCalledWith('/api/galleries/g1/favorites/seen', expect.anything())
  })
})
