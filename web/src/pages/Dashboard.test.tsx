import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { markPicksSeen } from '../lib/seenPicks'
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

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

const day = 86_400_000
const gallery = (over: object) => ({
  id: 'g1', slug: 'a', title: 'Smith wedding', createdAt: '2026-01-01T00:00:00Z', photoCount: 12, coverPhotoId: 'p1',
  hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null, ...over,
})
async function summaryOf(over: object) {
  vi.stubGlobal('fetch', vi.fn(async () => json({ galleries: [gallery(over)] })))
  renderDashboard()
  return (await screen.findByRole('link', { name: /Smith wedding/ })).textContent
}

describe('Dashboard', () => {
  it('lists galleries with photo counts, linking to each', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        json({
          galleries: [
            { id: 'g1', slug: 'a', title: 'Smith wedding', createdAt: '2026-01-01T00:00:00Z', photoCount: 12, coverPhotoId: 'p1', hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null },
            { id: 'g2', slug: 'b', title: 'Portraits', createdAt: '2026-01-02T00:00:00Z', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null },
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
            { id: 'g1', slug: 'a', title: 'Smith wedding', createdAt: '2026-01-01T00:00:00Z', photoCount: 12, coverPhotoId: 'p1', hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null },
            { id: 'g2', slug: 'b', title: 'Portraits', createdAt: '2026-01-02T00:00:00Z', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null },
            { id: 'g3', slug: 'c', title: 'Solo', createdAt: '2026-01-03T00:00:00Z', photoCount: 1, coverPhotoId: 'p3', hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null },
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
    expect(await screen.findByText(/^No galleries yet\./)).toBeInTheDocument()
  })

  it('creates a gallery and opens it', async () => {
    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
      init?.method === 'POST'
        ? json({ id: 'new1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 0, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null }, 201)
        : json({ galleries: [] }),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderDashboard()
    await screen.findByText(/^No galleries yet\./)
    fireEvent.click(screen.getByRole('button', { name: 'New gallery' }))
    fireEvent.change(screen.getByLabelText('Name it'), { target: { value: 'Smith wedding' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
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
    await screen.findByText(/^No galleries yet\./)
    fireEvent.click(screen.getByRole('button', { name: 'New gallery' }))
    fireEvent.change(screen.getByLabelText('Name it'), { target: { value: 'X' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    expect(await screen.findByText('Palla lost access to your Google Drive.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Reconnect Google' })).toHaveAttribute('href', '/auth/google')
  })

  it.each([
    [{}, '12 photos, no picks yet'],
    [{ pickerCount: 1 }, '12 photos, picks from 1 person'],
    [{ pickerCount: 3, expiresAt: new Date(Date.now() + 9 * day).toISOString() }, '12 photos, picks from 3 people'],
    [{ expiresAt: new Date(2100, 0, 15).toISOString() }, '12 photos, open until January 14, 2100'],
    [{ pickerCount: 3, expiresAt: '2020-01-01T00:00:00Z' }, '12 photos, closed'],
    [{ photoCount: 0, coverPhotoId: null }, 'Empty'],
  ])('sums up %j', async (over, line) => {
    expect(await summaryOf(over)).toContain(line)
  })

  it('points out picks made since the favorites were last opened', async () => {
    const over = { pickerCount: 1, lastPickAt: '2026-12-05T10:00:00.5Z' }
    expect(await summaryOf(over)).toContain('New picks')
    cleanup()
    markPicksSeen('g1', '2026-12-05T10:00:00.5Z')
    expect(await summaryOf(over)).not.toContain('New picks')
    cleanup()
    expect(await summaryOf({ ...over, lastPickAt: '2026-12-05T11:00:00Z' })).toContain('New picks')
  })

  it('on a phone, has room for one thing about each gallery', async () => {
    vi.stubGlobal('matchMedia', () => Object.assign(new EventTarget(), { matches: true }))
    expect(await summaryOf({ pickerCount: 2 })).toBe('Smith weddingPicks from 2 people')
    cleanup()
    expect(await summaryOf({})).toBe('Smith wedding12 photos')
  })

  it('puts the name field away on Cancel', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ galleries: [] })))
    renderDashboard()
    fireEvent.click(screen.getByRole('button', { name: 'New gallery' }))
    expect(screen.getByLabelText('Name it')).toHaveFocus()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByLabelText('Name it')).toBeNull()
    expect(screen.getByRole('button', { name: 'New gallery' })).toBeInTheDocument()
  })
})
