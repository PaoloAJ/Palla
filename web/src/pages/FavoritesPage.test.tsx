import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import FavoritesPage from './FavoritesPage'

function stub(visitors: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) =>
      url === '/api/galleries/g1/favorites'
        ? new Response(JSON.stringify({ visitors }), { status: 200 })
        : new Response(
            JSON.stringify({
              gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null },
              photos: [],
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
        <Route path="/galleries/:id/favorites" element={<FavoritesPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'clipboard')
})

describe('FavoritesPage', () => {
  it('says so when nobody has picked favorites', async () => {
    stub([])
    renderPage()
    expect(await screen.findByText('No favorites yet.')).toBeInTheDocument()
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
    expect(screen.getByText('IMG_3.JPG')).toBeInTheDocument()
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(screen.getAllByRole('button', { name: 'Copy filenames' })[0])
    })
    expect(writeText).toHaveBeenCalledWith('IMG_1, IMG_3')
    expect(screen.getByText('Copied.')).toBeInTheDocument()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(screen.queryByText('Copied.')).not.toBeInTheDocument()
  })

  it('says so when copying fails', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('denied'))
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    stub([{ email: 'a@x.com', since: '2026-12-01T00:00:00Z', photos: [{ id: 'p1', filename: 'IMG_1.JPG' }] }])
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Copy filenames' }))
    expect(await screen.findByText("Couldn't copy. Select the filenames and copy them by hand.")).toBeInTheDocument()
    expect(screen.queryByText('Copied.')).not.toBeInTheDocument()
  })

  it('shows Loading… first', async () => {
    stub([])
    renderPage()
    expect(screen.getByText('Loading…')).toBeInTheDocument()
    expect(await screen.findByText('No favorites yet.')).toBeInTheDocument()
    expect(screen.queryByText('Loading…')).toBeNull()
  })

  it('load failure shows the error', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'internal' }), { status: 500 })))
    renderPage()
    expect(await screen.findByText("Couldn't load favorites.")).toBeInTheDocument()
    expect(screen.queryByText('Loading…')).toBeNull()
  })
})
