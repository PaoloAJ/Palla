import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import Dashboard from './Dashboard'

function renderDashboard() {
  return render(
    <MemoryRouter initialEntries={['/galleries']}>
      <Routes>
        <Route path="/galleries" element={<Dashboard />} />
        <Route path="/galleries/:id" element={<p>gallery page</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })

afterEach(() => vi.unstubAllGlobals())

describe('Dashboard', () => {
  it('lists galleries with photo counts, linking to each', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        json({
          galleries: [
            { id: 'g1', slug: 'a', title: 'Smith wedding', createdAt: '2026-01-01T00:00:00Z', photoCount: 12, coverPhotoId: 'p1', hasPassword: false, downloads: true, expiresAt: null },
            { id: 'g2', slug: 'b', title: 'Portraits', createdAt: '2026-01-02T00:00:00Z', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null },
          ],
        }),
      ),
    )
    renderDashboard()
    const link = await screen.findByRole('link', { name: /Smith wedding/ })
    expect(link).toHaveAttribute('href', '/galleries/g1')
    expect(link).toHaveTextContent('12')
    expect(screen.getByRole('link', { name: /Portraits/ })).toHaveAttribute('href', '/galleries/g2')
  })

  it('shows each cover, or an empty block, and singular counts', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        json({
          galleries: [
            { id: 'g1', slug: 'a', title: 'Smith wedding', createdAt: '2026-01-01T00:00:00Z', photoCount: 12, coverPhotoId: 'p1', hasPassword: false, downloads: true, expiresAt: null },
            { id: 'g2', slug: 'b', title: 'Portraits', createdAt: '2026-01-02T00:00:00Z', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null },
            { id: 'g3', slug: 'c', title: 'Solo', createdAt: '2026-01-03T00:00:00Z', photoCount: 1, coverPhotoId: 'p3', hasPassword: false, downloads: true, expiresAt: null },
          ],
        }),
      ),
    )
    renderDashboard()
    const smith = await screen.findByRole('link', { name: /Smith wedding/ })
    expect(smith.querySelector('img')).toHaveAttribute('src', '/img/p1/s')
    expect(smith.querySelector('img')).toHaveAttribute('srcset', '/img/p1/s 267w, /img/p1/t 533w, /img/p1/m 1067w')
    expect(smith).toHaveTextContent('12 photos')
    const portraits = screen.getByRole('link', { name: /Portraits/ })
    expect(portraits.querySelector('img')).toBeNull()
    expect(portraits.querySelector('.cover-empty')).not.toBeNull()
    expect(screen.getByRole('link', { name: /Solo/ })).toHaveTextContent('1 photo')
    expect(screen.getByRole('link', { name: /Solo/ })).not.toHaveTextContent('1 photos')
  })

  it('says so when there are no galleries', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ galleries: [] })))
    renderDashboard()
    expect(await screen.findByText('No galleries yet.')).toBeInTheDocument()
  })

  it('creates a gallery and opens it', async () => {
    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
      init?.method === 'POST'
        ? json({ id: 'new1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null }, 201)
        : json({ galleries: [] }),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderDashboard()
    await screen.findByText('No galleries yet.')
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'Smith wedding' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create gallery' }))
    expect(await screen.findByText('gallery page')).toBeInTheDocument()
    const post = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')!
    expect(post[0]).toBe('/api/galleries')
    expect(post[1]?.body).toBe('{"title":"Smith wedding"}')
  })

  it('shows the reconnect message when Drive access was lost', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_url: string, init?: RequestInit) =>
        init?.method === 'POST' ? json({ error: 'reconnect_required' }, 409) : json({ galleries: [] }),
      ),
    )
    renderDashboard()
    await screen.findByText('No galleries yet.')
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'X' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create gallery' }))
    expect(await screen.findByText('Palla lost access to your Google Drive.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Reconnect Google' })).toHaveAttribute('href', '/auth/google')
  })
})
