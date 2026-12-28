import { act, createEvent, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import type { Photo } from '../api/types'
import * as uploader from '../lib/uploader'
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
          gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: photos.length, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null },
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
        <Route path="/galleries/:id" element={<GalleryPage />} />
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
    expect(img).toHaveAttribute('sizes', 'auto, (min-width: 640px) 360px, 240px')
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
    expect(await screen.findByText('Upload failed.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByAltText('a.jpg')).toBeInTheDocument()
    expect(uploadPhoto).toHaveBeenCalledTimes(2)
    expect(screen.queryByText('Upload failed.')).not.toBeInTheDocument()
  })

  it('says a file is too large in the browser without uploading it', async () => {
    stubGallery([])
    await renderPage()
    const big = file('big.jpg')
    Object.defineProperty(big, 'size', { value: (200 << 20) + 1 })
    choose(big)
    expect(await screen.findByText('This file is too large.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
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
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await screen.findByAltText('a.jpg')
    expect(uploadPhoto.mock.calls[0][3]?.state).toBeDefined()
    expect(uploadPhoto.mock.calls[1][3]?.state).toBe(uploadPhoto.mock.calls[0][3]?.state)
  })

  it('prevents the browser from navigating when a file is dropped outside the drop zone, and stops on unmount', async () => {
    stubGallery([])
    const { unmount } = render(
      <MemoryRouter initialEntries={['/galleries/g1']}>
        <Routes>
          <Route path="/galleries/:id" element={<GalleryPage />} />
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

  it('asks to sign in again when the session expired during an upload, with no Retry', async () => {
    stubGallery([])
    uploadPhoto.mockRejectedValue(new ApiError(401, 'unauthenticated'))
    await renderPage()
    choose(file('a.jpg'))
    expect(await screen.findByText('Your session has expired.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Sign in again' })).toHaveAttribute('href', '/auth/google')
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
  })

  it('asks to sign in again when the session expired while loading the gallery', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'unauthenticated' }), { status: 401 })))
    render(
      <MemoryRouter initialEntries={['/galleries/g1']}>
        <Routes>
          <Route path="/galleries/:id" element={<GalleryPage />} />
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
          <Route path="/galleries/:id" element={<GalleryPage />} />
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
            gallery: { id: 'g1', slug: 'abc123def456', title: 'Smith wedding', createdAt: '', photoCount: 1, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null },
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
            gallery: { id: 'g1', slug: 'abc123def456', title: 'Smith wedding', createdAt: '', photoCount: 1, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: '2020-01-01T00:00:00Z' },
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

  it('drop area has no inline style', async () => {
    stubSlugGallery()
    await renderPage()
    const drop = screen.getByText('Drop photos here, or').closest('.drop')
    expect(drop).not.toBeNull()
    expect(drop).not.toHaveAttribute('style')
  })
})

describe('gallery page links, deletes and missing photos', () => {
  const galleryBody = (photos: Photo[]) =>
    JSON.stringify({
      gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: photos.length, coverPhotoId: null, hasPassword: false, downloads: true, expiresAt: null },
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

  it('links to settings and favorites', async () => {
    stubGallery([])
    await renderPage()
    expect(screen.getByRole('link', { name: 'Palla' })).toHaveAttribute('href', '/')
    expect(screen.getByRole('link', { name: 'All galleries' })).toHaveAttribute('href', '/galleries')
    expect(screen.getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/galleries/g1/settings')
    expect(screen.getByRole('link', { name: 'Favorites' })).toHaveAttribute('href', '/galleries/g1/favorites')
  })

  it('delete confirmed removes the photo', async () => {
    const f = stubWithDelete([photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2)], () => new Response(null, { status: 204 }))
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    const tile = screen.getByAltText('a.jpg').closest('li')!
    fireEvent.click(within(tile).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(screen.queryByAltText('a.jpg')).not.toBeInTheDocument())
    expect(confirm).toHaveBeenCalledWith('Delete a.jpg? It moves to your Google Drive trash.')
    expect(deletes(f).map((c) => c[0])).toEqual(['/api/photos/p1'])
    expect(screen.getByAltText('b.jpg')).toBeInTheDocument()
  })

  it('delete cancelled keeps it', async () => {
    const f = stubWithDelete([photo('p1', 'a.jpg')], () => new Response(null, { status: 204 }))
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(screen.getByAltText('a.jpg')).toBeInTheDocument()
    expect(deletes(f)).toHaveLength(0)
  })

  it('delete failure shows reconnect message', async () => {
    stubWithDelete([photo('p1', 'a.jpg'), photo('p2', 'b.jpg', 4000, 3000, 2)], () =>
      new Response(JSON.stringify({ error: 'reconnect_required' }), { status: 409 }),
    )
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    const tile = screen.getByAltText('a.jpg').closest('li')!
    fireEvent.click(within(tile).getByRole('button', { name: 'Delete' }))
    expect(await within(tile).findByText('Palla lost access to your Google Drive.')).toBeInTheDocument()
    expect(within(tile).getByRole('link', { name: 'Reconnect Google' })).toHaveAttribute('href', '/auth/google')
    expect(screen.getByAltText('a.jpg')).toBeInTheDocument()
    expect(within(tile).getByRole('button', { name: 'Delete' })).toBeEnabled()
  })

  it('missing photo shows the note', async () => {
    const f = stubWithDelete([photo('p1', 'a.jpg'), { ...photo('p2', 'gone.jpg', 4000, 3000, 2), status: 'missing' }], () =>
      new Response(null, { status: 204 }),
    )
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    const note = screen.getByText('Missing from Drive')
    const tile = note.closest('li')!
    expect(tile.querySelector('img')).toBeNull()
    // With no image to show, the filename says which photo is gone.
    expect(within(tile).getByText('gone.jpg')).toBeVisible()
    expect(within(tile).getByText('gone.jpg').closest('.photo-meta')).not.toBeNull()
    expect(screen.queryByText('a.jpg')).toBeNull()
    expect(screen.getAllByText('Missing from Drive')).toHaveLength(1)
    fireEvent.click(within(tile).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(screen.queryByText('Missing from Drive')).not.toBeInTheDocument())
    expect(deletes(f).map((c) => c[0])).toEqual(['/api/photos/p2'])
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
    const button = screen.getByRole('button', { name: 'Delete' })
    fireEvent.click(button)
    await waitFor(() => expect(button).toBeDisabled())
    fireEvent.click(button)
    expect(deletes(f)).toHaveLength(1)
    finish()
    await waitFor(() => expect(screen.queryByAltText('a.jpg')).not.toBeInTheDocument())
  })

  it("delete shows Couldn't delete on a 500", async () => {
    stubWithDelete([photo('p1', 'a.jpg')], () => new Response(JSON.stringify({ error: 'internal' }), { status: 500 }))
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText("Couldn't delete. Please try again.")).toBeInTheDocument()
    expect(screen.getByAltText('a.jpg')).toBeInTheDocument()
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
