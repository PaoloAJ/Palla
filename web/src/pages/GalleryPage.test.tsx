import { fireEvent, render, screen, waitFor } from '@testing-library/react'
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

const photo = (id: string, filename: string, w = 4000, h = 3000): Photo => ({
  id,
  filename,
  width: w,
  height: h,
  takenAt: null,
  position: 1,
})

function stubGallery(photos: Photo[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () =>
      new Response(
        JSON.stringify({
          gallery: { id: 'g1', slug: 's', title: 'Smith wedding', createdAt: '', photoCount: photos.length },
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
})
