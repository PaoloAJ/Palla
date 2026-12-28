import { act, createEvent, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import type { Photo } from '../api/types'
import * as uploader from '../lib/uploader'
import GalleryLayout from './GalleryLayout'
import GalleryPage from './GalleryPage'

vi.mock('../lib/uploader', async () => {
  const actual = await vi.importActual<typeof import('../lib/uploader')>('../lib/uploader')
  return { ...actual, uploadPhoto: vi.fn() }
})

const uploadPhoto = vi.mocked(uploader.uploadPhoto)

const photo = (id: string, filename: string, w = 4000, h = 3000, position = 1): Photo => ({
  id,
  filename,
  width: w,
  height: h,
  takenAt: null,
  position,
  status: 'ready',
})

function stubGallery(photos: Photo[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () =>
      new Response(
        JSON.stringify({
          gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: photos.length, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null, newPicks: false },
          photos,
        }),
        { status: 200 },
      ),
    ),
  )
}

async function renderPage() {
  render(
    <MemoryRouter initialEntries={['/galleries/g1']}>
      <Routes>
        <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route index element={<GalleryPage />} />
          <Route path="settings" element={<p>settings tab</p>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
  await screen.findByRole('heading', { name: 'Smith wedding' })
}

const file = (name: string, type = 'image/jpeg') => new File(['x'], name, { type })

function choose(...files: File[]) {
  fireEvent.change(screen.getByLabelText('Choose photos'), { target: { files } })
}

beforeEach(() => {
  uploadPhoto.mockReset()
})
afterEach(() => vi.unstubAllGlobals())

describe('GalleryPage', () => {
  it('renders each photo with fixed dimensions and lazy loading', async () => {
    stubGallery([photo('p1', 'a.jpg', 3000, 2000), photo('p2', 'b.jpg', 2000, 3000)])
    await renderPage()
    const img = screen.getByAltText('a.jpg')
    expect(img).toHaveAttribute('src', '/img/p1/s')
    expect(img).toHaveAttribute('loading', 'lazy')
    expect(img).toHaveAttribute('srcset', '/img/p1/s 400w, /img/p1/t 800w, /img/p1/m 1600w')
    expect(img).toHaveAttribute('sizes', 'auto, (min-width: 640px) 450px, 240px')
    expect(screen.getByAltText('b.jpg')).toHaveAttribute('srcset', '/img/p2/s 267w, /img/p2/t 533w, /img/p2/m 1067w')
    expect(img).toHaveAttribute('width', '3000')
    expect(img).toHaveAttribute('height', '2000')
    expect(screen.getByAltText('b.jpg')).toHaveAttribute('height', '3000')
  })

  it('uploads chosen files sorted by filename', async () => {
    stubGallery([])
    uploadPhoto.mockImplementation(async (_g, f) => photo(`id-${f.name}`, f.name))
    await renderPage()
    choose(file('b.jpg'), file('a.jpg'))
    await waitFor(() => expect(uploadPhoto).toHaveBeenCalledTimes(2))
    expect(uploadPhoto.mock.calls.map((c) => [c[0], c[1].name])).toEqual([
      ['g1', 'a.jpg'],
      ['g1', 'b.jpg'],
    ])
  })

  it('shows a failure for one file while the other completes into the grid', async () => {
    stubGallery([])
    uploadPhoto.mockImplementation(async (_g, f) => {
      if (f.name === 'a.jpg') throw new ApiError(409, 'storage_full')
      return photo('p-b', f.name)
    })
    await renderPage()
    choose(file('a.jpg'), file('b.jpg'))
    expect(await screen.findByText('Your Google Drive is full. Free up space and try again.')).toBeInTheDocument()
    expect(await screen.findByAltText('b.jpg')).toHaveAttribute('src', '/img/p-b/s')
  })

  it('rejects unsupported types in the browser', async () => {
    stubGallery([])
    await renderPage()
    choose(file('shot.heic', 'image/heic'))
    expect(await screen.findByText('Only JPEG and PNG photos are supported.')).toBeInTheDocument()
    expect(uploadPhoto).not.toHaveBeenCalled()
  })

  it('offers reconnecting when Drive access was lost', async () => {
    stubGallery([])
    uploadPhoto.mockRejectedValue(new ApiError(409, 'reconnect_required'))
    await renderPage()
    choose(file('a.jpg'))
    expect(await screen.findByText('Palla lost access to your Google Drive.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Reconnect Google' })).toHaveAttribute('href', '/auth/google')
  })

  it('says a file is too large', async () => {
    stubGallery([])
    uploadPhoto.mockRejectedValue(new ApiError(413, 'too_large'))
    await renderPage()
    choose(file('a.jpg'))
    expect(await screen.findByText('This file is too large.')).toBeInTheDocument()
  })

  it('retries a generic failure for that file', async () => {
    stubGallery([])
    uploadPhoto.mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce(photo('p1', 'a.jpg'))
    await renderPage()
    choose(file('a.jpg'))
    expect(await screen.findByText("a.jpg didn't upload.")).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByAltText('a.jpg')).toBeInTheDocument()
    expect(uploadPhoto).toHaveBeenCalledTimes(2)
    expect(screen.queryByText("a.jpg didn't upload.")).not.toBeInTheDocument()
  })

  it('says a file is too large in the browser without uploading it', async () => {
    stubGallery([])
    await renderPage()
    const big = file('big.jpg')
    Object.defineProperty(big, 'size', { value: (200 << 20) + 1 })
    choose(big)
    expect(await screen.findByText('This file is too large.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
    expect(uploadPhoto).not.toHaveBeenCalled()
  })

  it('keeps completed photos in position order, not completion order', async () => {
    stubGallery([photo('p0', 'existing.jpg', 4000, 3000, 1)])
    const done: Record<string, Photo> = { 'a.jpg': photo('pa', 'a.jpg', 4000, 3000, 2), 'b.jpg': photo('pb', 'b.jpg', 4000, 3000, 3) }
    let releaseA!: () => void
    uploadPhoto.mockImplementation(async (_g, f) => {
      if (f.name === 'a.jpg') await new Promise<void>((r) => (releaseA = r))
      return done[f.name]
    })
    await renderPage()
    choose(file('a.jpg'), file('b.jpg'))
    await screen.findByAltText('b.jpg')
    releaseA()
    await screen.findByAltText('a.jpg')
    expect(screen.getAllByRole('img').map((i) => i.getAttribute('alt'))).toEqual(['existing.jpg', 'a.jpg', 'b.jpg'])
  })

  it('lets each file register only after the previous one registered or failed', async () => {
    stubGallery([])
    const order: string[] = []
    uploadPhoto.mockImplementation(async (_g, f, _p, opts) => {
      await opts?.registerAfter
      order.push(f.name)
      if (f.name === 'a.jpg') throw new Error('resize failed')
      opts?.onRegistered?.()
      return photo('p-' + f.name, f.name)
    })
    await renderPage()
    choose(file('c.jpg'), file('b.jpg'), file('a.jpg'))
    await screen.findByAltText('c.jpg')
    expect(order).toEqual(['a.jpg', 'b.jpg', 'c.jpg'])
  })

  it('retries with the same upload state so finished steps are skipped', async () => {
    stubGallery([])
    uploadPhoto.mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce(photo('p1', 'a.jpg'))
    await renderPage()
    choose(file('a.jpg'))
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }))
    await screen.findByAltText('a.jpg')
    expect(uploadPhoto.mock.calls[0][3]?.state).toBeDefined()
    expect(uploadPhoto.mock.calls[1][3]?.state).toBe(uploadPhoto.mock.calls[0][3]?.state)
  })

  it('keeps the browser from opening a dropped file, and stops on unmount', async () => {
    stubGallery([])
    const { unmount } = render(
      <MemoryRouter initialEntries={['/galleries/g1']}>
        <Routes>
          <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route index element={<GalleryPage />} />
          <Route path="settings" element={<p>settings tab</p>} />
        </Route>
        </Routes>
      </MemoryRouter>,
    )
    await screen.findByRole('heading', { name: 'Smith wedding' })
    for (const ev of [createEvent.dragOver(window), createEvent.drop(window)]) {
      fireEvent(window, ev)
      expect(ev.defaultPrevented).toBe(true)
    }
    unmount()
    const after = createEvent.drop(window)
    fireEvent(window, after)
    expect(after.defaultPrevented).toBe(false)
  })

  it('warns before leaving the page only while an upload is running', async () => {
    stubGallery([])
    let finish!: () => void
    uploadPhoto.mockImplementation(async (_g, f) => {
      await new Promise<void>((r) => (finish = r))
      return photo('p1', f.name)
    })
    await renderPage()
    const unload = () => {
      const ev = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(ev)
      return ev.defaultPrevented
    }
    expect(unload()).toBe(false)
    choose(file('a.jpg'))
    await waitFor(() => expect(unload()).toBe(true))
    finish()
    await screen.findByAltText('a.jpg')
    await waitFor(() => expect(unload()).toBe(false))
  })

  it('asks to sign in again when the session expired during an upload, with no way to retry', async () => {
    stubGallery([])
    uploadPhoto.mockRejectedValue(new ApiError(401, 'unauthenticated'))
    await renderPage()
    choose(file('a.jpg'))
    expect(await screen.findByText('Your session has expired.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Sign in again' })).toHaveAttribute('href', '/auth/google')
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
  })

  it('asks to sign in again when the session expired while loading the gallery', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'unauthenticated' }), { status: 401 })))
    render(
      <MemoryRouter initialEntries={['/galleries/g1']}>
        <Routes>
          <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route index element={<GalleryPage />} />
          <Route path="settings" element={<p>settings tab</p>} />
        </Route>
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByText('Your session has expired.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Sign in again' })).toHaveAttribute('href', '/auth/google')
  })

  it('still says it could not load the gallery for other failures', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })))
    render(
      <MemoryRouter initialEntries={['/galleries/g1']}>
        <Routes>
          <Route path="/galleries/:id" element={<GalleryLayout />}>
          <Route index element={<GalleryPage />} />
          <Route path="settings" element={<p>settings tab</p>} />
        </Route>
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByText("Couldn't load this gallery.")).toBeInTheDocument()
  })
})

describe('gallery page restyle', () => {
  function stubSlugGallery() {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            gallery: { id: 'g1', slug: 'abc123def456', title: 'Smith wedding', createdAt: '', photoCount: 1, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null, newPicks: false },
            photos: [photo('p1', 'a.jpg', 3000, 2000)],
          }),
          { status: 200 },
        ),
      ),
    )
  }

  function stubClipboard(writeText: (text: string) => Promise<void>) {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  }

  afterEach(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(navigator, 'clipboard')
  })

  it('copies the client link and resets the label after two seconds', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    stubClipboard(writeText)
    stubSlugGallery()
    await renderPage()
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Copy link' }))
    })
    expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/g/abc123def456`)
    expect(screen.getByText('Link copied')).toBeInTheDocument()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeInTheDocument()
  })

  it('restarts the two seconds when the link is copied again', async () => {
    stubClipboard(vi.fn().mockResolvedValue(undefined))
    stubSlugGallery()
    await renderPage()
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Copy link' }))
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500)
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Link copied' }))
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500)
    })
    expect(screen.getByText('Link copied')).toBeInTheDocument()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500)
    })
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeInTheDocument()
  })

  it('says so when copying fails', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('denied'))
    stubClipboard(writeText)
    stubSlugGallery()
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Copy link' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't copy. Select the link and copy it by hand.")
    expect(screen.queryByText('Link copied')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeInTheDocument()
  })

  it('copies on a plain-http page that has no clipboard API', async () => {
    const execCommand = vi.fn(() => true)
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })
    try {
      stubSlugGallery()
      await renderPage()
      fireEvent.click(screen.getByRole('button', { name: 'Copy link' }))
      expect(await screen.findByText('Link copied')).toBeInTheDocument()
      expect(execCommand).toHaveBeenCalledWith('copy')
    } finally {
      Reflect.deleteProperty(document, 'execCommand')
    }
  })

  it('shows the client link', async () => {
    stubSlugGallery()
    await renderPage()
    expect(screen.getByRole('link', { name: /\/g\/abc123def456/ })).toHaveAttribute('href', '/g/abc123def456')
  })

  it('expired gallery shows the expired note instead of the link', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            gallery: { id: 'g1', slug: 'abc123def456', title: 'Smith wedding', createdAt: '', photoCount: 1, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: '2020-01-01T00:00:00Z', pickerCount: 0, lastPickAt: null, newPicks: false },
            photos: [photo('p1', 'a.jpg', 3000, 2000)],
          }),
          { status: 200 },
        ),
      ),
    )
    await renderPage()
    expect(screen.getByText('Expired. Clients see Not found. Set a new date in Settings; that gives the gallery a new link.')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /\/g\/abc123def456/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Copy link' })).not.toBeInTheDocument()
  })

  it('photos sit in the justified grid', async () => {
    stubSlugGallery()
    await renderPage()
    expect(screen.getByAltText('a.jpg').closest('li')).toHaveStyle({ '--r': '1.5' })
  })
})

describe('gallery page links, deletes and missing photos', () => {
  const galleryBody = (photos: Photo[]) =>
    JSON.stringify({
      gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: photos.length, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 0, lastPickAt: null, newPicks: false },
      photos,
    })

  function stubWithDelete(photos: Photo[], onDelete: () => Response) {
    const f = vi.fn(async (_u: string, init?: RequestInit) =>
      init?.method === 'DELETE' ? onDelete() : new Response(galleryBody(photos), { status: 200 }),
    )
    vi.stubGlobal('fetch', f)
    return f
  }

  const deletes = (f: ReturnType<typeof stubWithDelete>) => f.mock.calls.filter((c) => c[1]?.method === 'DELETE')

  afterEach(() => vi.restoreAllMocks())

  const select = (...filenames: string[]) => {
    fireEvent.click(screen.getByRole('button', { name: 'Select' }))
    for (const f of filenames) fireEvent.click(screen.getByRole('button', { name: `Select ${f}` }))
  }
  const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))

  it('has tabs for photos, favorites and settings', async () => {
    stubGallery([])
    await renderPage()
    expect(screen.getByRole('link', { name: 'Palla' })).toHaveAttribute('href', '/')
    expect(screen.getByRole('link', { name: 'Galleries' })).toHaveAttribute('href', '/galleries')
    expect(screen.getByRole('link', { name: 'Account' })).toHaveAttribute('href', '/account')
    const tabs = within(screen.getByRole('navigation', { name: 'Gallery' }))
    expect(tabs.getByRole('link', { name: 'Photos' })).toHaveAttribute('aria-current', 'page')
    expect(tabs.getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/galleries/g1/settings')
    expect(tabs.getByRole('link', { name: 'Favorites' })).toHaveAttribute('href', '/galleries/g1/favorites')
  })

  it('has nothing to select or delete until Select is pressed', async () => {
    stubGallery([photo('p1', 'a.jpg')])
    await renderPage()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Select a.jpg' })).toBeNull()
    select('a.jpg')
    expect(screen.getByRole('button', { name: 'Select a.jpg' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText('1 selected')).toBeInTheDocument()
    press('Select a.jpg')
    expect(screen.getByText('0 selected')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled()
    press('Done')
    expect(screen.queryByRole('button', { name: 'Select a.jpg' })).toBeNull()
  })

  it('deletes one selected photo after asking', async () => {
    const f = stubWithDelete([photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2)], () => new Response(null, { status: 204 }))
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    select('a.jpg')
    press('Delete')
    await waitFor(() => expect(screen.queryByAltText('a.jpg')).not.toBeInTheDocument())
    expect(confirm).toHaveBeenCalledWith('Delete a.jpg? It moves to your Google Drive trash.')
    expect(deletes(f).map((c) => c[0])).toEqual(['/api/photos/p1'])
    expect(screen.getByAltText('b.jpg')).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Select' })).toBeInTheDocument()
  })

  it('deletes several at once after asking once', async () => {
    const f = stubWithDelete(
      [photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2), photo('p3', 'c.jpg', 4000, 3000, 3)],
      () => new Response(null, { status: 204 }),
    )
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    select('a.jpg', 'c.jpg')
    press('Delete')
    await waitFor(() => expect(screen.queryByAltText('c.jpg')).not.toBeInTheDocument())
    expect(confirm.mock.calls).toEqual([['Delete 2 photos? They move to your Google Drive trash.']])
    expect(deletes(f).map((c) => c[0])).toEqual(['/api/photos/p1', '/api/photos/p3'])
    expect(screen.getByAltText('b.jpg')).toBeInTheDocument()
  })

  it('delete cancelled keeps the photo and the selection', async () => {
    const f = stubWithDelete([photo('p1', 'a.jpg')], () => new Response(null, { status: 204 }))
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    select('a.jpg')
    press('Delete')
    expect(screen.getByAltText('a.jpg')).toBeInTheDocument()
    expect(screen.getByText('1 selected')).toBeInTheDocument()
    expect(deletes(f)).toHaveLength(0)
  })

  it('delete failure shows the reconnect message and keeps the selection', async () => {
    stubWithDelete([photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2)], () =>
      new Response(JSON.stringify({ error: 'reconnect_required' }), { status: 409 }),
    )
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    select('a.jpg')
    press('Delete')
    expect(await screen.findByText('Palla lost access to your Google Drive.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Reconnect Google' })).toHaveAttribute('href', '/auth/google')
    expect(screen.getByAltText('a.jpg')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Select a.jpg' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: 'Delete' })).toBeEnabled()
  })

  it('leaves only the photos that could not be deleted selected, and names them', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (u: string, init?: RequestInit) =>
        init?.method === 'DELETE'
          ? new Response(u.endsWith('p2') ? JSON.stringify({ error: 'internal' }) : null, { status: u.endsWith('p2') ? 500 : 204 })
          : new Response(galleryBody([photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2)]), { status: 200 }),
      ),
    )
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    select('a.jpg', 'b.jpg')
    press('Delete')
    expect(await screen.findByText("Couldn't delete b.jpg. Please try again.")).toBeInTheDocument()
    expect(screen.queryByAltText('a.jpg')).not.toBeInTheDocument()
    expect(screen.getByText('1 selected')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Select b.jpg' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('delete is disabled while in flight', async () => {
    let finish!: () => void
    const f = vi.fn(async (_u: string, init?: RequestInit) =>
      init?.method === 'DELETE'
        ? new Promise<Response>((resolve) => (finish = () => resolve(new Response(null, { status: 204 }))))
        : new Response(galleryBody([photo('p1', 'a.jpg')]), { status: 200 }),
    )
    vi.stubGlobal('fetch', f)
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    select('a.jpg')
    const button = screen.getByRole('button', { name: 'Delete' })
    fireEvent.click(button)
    await waitFor(() => expect(button).toBeDisabled())
    fireEvent.click(button)
    expect(deletes(f)).toHaveLength(1)
    finish()
    await waitFor(() => expect(screen.queryByAltText('a.jpg')).not.toBeInTheDocument())
  })

  it('uses one selected photo as the cover', async () => {
    const f = vi.fn(async (_u: string, init?: RequestInit) =>
      init?.method === 'PATCH'
        ? new Response(JSON.stringify({ ...JSON.parse(galleryBody([])).gallery, coverPhotoId: 'p2' }), { status: 200 })
        : new Response(galleryBody([photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2)]), { status: 200 }),
    )
    vi.stubGlobal('fetch', f)
    await renderPage()
    select('a.jpg', 'b.jpg')
    expect(screen.getByRole('button', { name: 'Use as cover' })).toBeDisabled()
    press('Select a.jpg')
    press('Use as cover')
    expect(await screen.findByText('b.jpg is the cover now.')).toBeInTheDocument()
    const patch = f.mock.calls.find((c) => c[1]?.method === 'PATCH')!
    expect(patch[0]).toBe('/api/galleries/g1')
    expect(patch[1]!.body).toBe('{"coverPhotoId":"p2"}')
    expect(screen.getByRole('button', { name: 'Select' })).toBeInTheDocument()
  })

  it('a missing photo says so, can be deleted, and cannot be the cover', async () => {
    const f = stubWithDelete([photo('p1', 'a.jpg'), { ...photo('p2', 'gone.jpg', 4000, 3000, 2), status: 'missing' }], () =>
      new Response(null, { status: 204 }),
    )
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    const tile = screen.getByText('Missing from Drive').closest('li')!
    expect(tile.querySelector('img')).toBeNull()
    // With no image to show, the filename says which photo is gone.
    expect(within(tile).getByText('gone.jpg')).toBeVisible()
    expect(screen.queryByText('a.jpg')).toBeNull()
    expect(screen.getAllByText('Missing from Drive')).toHaveLength(1)
    select('gone.jpg')
    expect(screen.getByRole('button', { name: 'Use as cover' })).toBeDisabled()
    press('Delete')
    await waitFor(() => expect(screen.queryByText('Missing from Drive')).not.toBeInTheDocument())
    expect(deletes(f).map((c) => c[0])).toEqual(['/api/photos/p2'])
  })

  describe('check again', () => {
    const missing = () => ({ ...photo('p2', 'gone.jpg', 4000, 3000, 2), status: 'missing' as const })

    function stubRecheck(respond: () => Response | Promise<Response>) {
      const f = vi.fn(async (u: string, init?: RequestInit) =>
        init?.method === 'POST' && u === '/api/photos/p2/recheck'
          ? respond()
          : new Response(galleryBody([photo('p1', 'a.jpg'), missing()]), { status: 200 }),
      )
      vi.stubGlobal('fetch', f)
      return f
    }
    const tile = () => screen.getByText('Missing from Drive').closest('li')!

    it('restores a photo', async () => {
      const f = stubRecheck(() => new Response(JSON.stringify({ ...photo('p2', 'gone.jpg', 4000, 3000, 2) }), { status: 200 }))
      await renderPage()
      const li = tile()
      fireEvent.click(within(li).getByRole('button', { name: 'Check again' }))
      await waitFor(() => expect(within(li).getByAltText('gone.jpg')).toBeInTheDocument())
      expect(screen.queryByText('Missing from Drive')).toBeNull()
      expect(within(li).queryByRole('button', { name: 'Check again' })).toBeNull()
      expect(f.mock.calls.filter((c) => c[1]?.method === 'POST').map((c) => c[0])).toEqual(['/api/photos/p2/recheck'])
    })

    it('says still missing', async () => {
      stubRecheck(() => new Response(JSON.stringify(missing()), { status: 200 }))
      await renderPage()
      const li = tile()
      fireEvent.click(within(li).getByRole('button', { name: 'Check again' }))
      expect(await within(li).findByText('Still missing from Drive.')).toBeInTheDocument()
      expect(within(li).getByRole('button', { name: 'Check again' })).toBeEnabled()
    })

    it('shows reconnect on 409', async () => {
      stubRecheck(() => new Response(JSON.stringify({ error: 'reconnect_required' }), { status: 409 }))
      await renderPage()
      const li = tile()
      fireEvent.click(within(li).getByRole('button', { name: 'Check again' }))
      expect(await within(li).findByText('Palla lost access to your Google Drive.')).toBeInTheDocument()
      expect(within(li).getByRole('link', { name: 'Reconnect Google' })).toHaveAttribute('href', '/auth/google')
    })

    it('shows the error on any other failure', async () => {
      stubRecheck(() => new Response(JSON.stringify({ error: 'internal' }), { status: 500 }))
      await renderPage()
      const li = tile()
      fireEvent.click(within(li).getByRole('button', { name: 'Check again' }))
      expect(await within(li).findByText("Couldn't check. Please try again.")).toBeInTheDocument()
    })

    it('is disabled while checking', async () => {
      let finish!: () => void
      const f = stubRecheck(() => new Promise<Response>((resolve) => (finish = () => resolve(new Response(JSON.stringify(missing()), { status: 200 })))))
      await renderPage()
      const li = tile()
      const button = within(li).getByRole('button', { name: 'Check again' })
      fireEvent.click(button)
      await waitFor(() => expect(button).toBeDisabled())
      fireEvent.click(button)
      expect(f.mock.calls.filter((c) => c[1]?.method === 'POST')).toHaveLength(1)
      finish()
      await waitFor(() => expect(button).toBeEnabled())
    })
  })
})

describe('uploading', () => {
  it('counts a whole batch on one line, then says how many were added', async () => {
    stubGallery([])
    const finish: (() => void)[] = []
    uploadPhoto.mockImplementation(async (_g, f) => {
      await new Promise<void>((r) => finish.push(r))
      return photo(`id-${f.name}`, f.name)
    })
    await renderPage()
    choose(file('a.jpg'), file('b.jpg'), file('c.jpg'))
    expect(await screen.findByText('Uploading 1 of 3')).toBeInTheDocument()
    expect(screen.getAllByRole('progressbar')).toHaveLength(1)
    await waitFor(() => expect(finish).toHaveLength(3))
    finish[0]()
    expect(await screen.findByText('Uploading 2 of 3')).toBeInTheDocument()
    finish[1]()
    finish[2]()
    expect(await screen.findByText('3 photos added.')).toBeInTheDocument()
    expect(screen.queryByRole('progressbar')).toBeNull()
  })

  it('groups files that failed for the same reason, and can dismiss them', async () => {
    stubGallery([])
    await renderPage()
    choose(...['a', 'b', 'c', 'd'].map((n) => file(`${n}.heic`, 'image/heic')))
    expect(await screen.findByText("a.heic, b.heic and 2 more didn't upload.")).toBeInTheDocument()
    expect(screen.getAllByText('Only JPEG and PNG photos are supported.')).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByText('Only JPEG and PNG photos are supported.')).toBeNull()
  })

  it('takes files dropped anywhere on the page', async () => {
    stubGallery([])
    uploadPhoto.mockResolvedValue(photo('p1', 'a.jpg'))
    await renderPage()
    const dataTransfer = { types: ['Files'], files: [file('a.jpg')] }
    fireEvent.dragOver(document.body, { dataTransfer })
    expect(screen.getByText('Drop to add to Smith wedding')).toBeInTheDocument()
    fireEvent.drop(document.body, { dataTransfer })
    expect(screen.queryByText('Drop to add to Smith wedding')).toBeNull()
    expect(await screen.findByAltText('a.jpg')).toBeInTheDocument()
  })

  it('ignores a photo dragged from the page itself', async () => {
    stubGallery([photo('p1', 'a.jpg')])
    await renderPage()
    const dataTransfer = { types: ['text/uri-list', 'Files'], files: [file('a.jpg')] }
    fireEvent.dragStart(screen.getByAltText('a.jpg'), { dataTransfer })
    fireEvent.dragOver(document.body, { dataTransfer })
    expect(screen.queryByText('Drop to add to Smith wedding')).toBeNull()
    fireEvent.drop(document.body, { dataTransfer })
    expect(uploadPhoto).not.toHaveBeenCalled()
  })

  it('goes on while another tab is open', async () => {
    stubGallery([])
    let finish!: () => void
    uploadPhoto.mockImplementation(async (_g, f) => {
      await new Promise<void>((r) => (finish = r))
      return photo('p1', f.name)
    })
    await renderPage()
    choose(file('a.jpg'))
    await screen.findByText('Uploading 1 of 1')
    fireEvent.click(screen.getByRole('link', { name: 'Settings' }))
    expect(await screen.findByText('settings tab')).toBeInTheDocument()
    expect(screen.getByText('Uploading 1 of 1')).toBeInTheDocument()
    finish()
    expect(await screen.findByText('1 photo added.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('link', { name: 'Photos' }))
    expect(await screen.findByAltText('a.jpg')).toBeInTheDocument()
  })
})

describe('on a phone', () => {
  beforeEach(() => {
    vi.stubGlobal('matchMedia', () => Object.assign(new EventTarget(), { matches: true }))
  })

  it('keeps Copy link and Add photos in one bar, and says who picked', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: 1, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null, pickerCount: 2, lastPickAt: '2026-12-01T00:00:00Z', newPicks: false },
            photos: [photo('p1', 'a.jpg')],
          }),
          { status: 200 },
        ),
      ),
    )
    await renderPage()
    expect(screen.getByText('1 photo, picks from 2 people')).toBeInTheDocument()
    const bar = screen.getByRole('button', { name: 'Copy link' }).parentElement!
    expect(within(bar).getByRole('button', { name: 'Add photos' })).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Add photos' })).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'Select' }))
    fireEvent.click(screen.getByRole('button', { name: 'Select a.jpg' }))
    expect(screen.getByRole('button', { name: 'Delete 1' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Copy link' })).toBeNull()
  })
})
