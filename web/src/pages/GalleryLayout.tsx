import { useCallback, useEffect, useRef, useState } from 'react'
import type { Dispatch, SetStateAction } from 'react'
import { NavLink, Outlet, useOutletContext, useParams } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { Gallery, Photo } from '../api/types'
import AppHeader from '../components/AppHeader'
import ErrorMessage from '../components/ErrorMessage'
import UploadLine from '../components/UploadLine'
import { isExpired } from '../lib/expiry'
import { useCopy } from '../lib/useCopy'
import { usePhone } from '../lib/usePhone'
import { useUploads } from '../lib/useUploads'
import { people, photos as photoCount } from '../lib/wording'

const byPosition = (a: Photo, b: Photo) => a.position - b.position

export type GalleryContext = {
  gallery: Gallery
  setGallery: (g: Gallery) => void
  // In gallery order, the ones missing from Drive included.
  photos: Photo[]
  setPhotos: Dispatch<SetStateAction<Photo[]>>
  phone: boolean
  choosePhotos: () => void
  // null once the gallery has expired and its link leads nowhere.
  copyLink: (() => void) | null
  linkCopied: boolean
  // Where a tab puts its main action and its tools, beside the title and the
  // tabs. null until the page has drawn them.
  headSlot: HTMLElement | null
  toolSlot: HTMLElement | null
}
export const useGallery = () => useOutletContext<GalleryContext>()

// The title, link and tabs around one gallery's Photos, Favorites and
// Settings. Uploads live here, so they go on while the tabs change.
export default function GalleryLayout() {
  const { id = '' } = useParams()
  return <OneGallery key={id} id={id} />
}

function OneGallery({ id }: { id: string }) {
  const [gallery, setGallery] = useState<Gallery | null>(null)
  const [photos, setPhotos] = useState<Photo[]>([])
  const [loadFailed, setLoadFailed] = useState<string | null>(null)
  const [dropping, setDropping] = useState(false)
  const [headSlot, setHeadSlot] = useState<HTMLElement | null>(null)
  const [toolSlot, setToolSlot] = useState<HTMLElement | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const phone = usePhone()
  const { copy, copied, copyFailed } = useCopy()
  const addPhoto = useCallback((photo: Photo) => setPhotos((ps) => [...ps, photo].sort(byPosition)), [])
  const uploads = useUploads(id, addPhoto)

  useEffect(() => {
    api.getGallery(id).then(
      (res) => {
        setGallery(res.gallery)
        setPhotos([...res.photos].sort(byPosition))
      },
      (err) => setLoadFailed(errorCode(err)),
    )
  }, [id])

  // The whole page takes dropped files. Nothing dropped may navigate away,
  // which would kill running uploads, and a photo dragged from the page itself
  // is only a small copy, so it isn't uploaded.
  const addFiles = useRef(uploads.add)
  addFiles.current = uploads.add
  const ready = gallery !== null
  useEffect(() => {
    let fromPage = false
    const hasFiles = (e: DragEvent) => ready && !fromPage && Array.from(e.dataTransfer?.types ?? []).includes('Files')
    const onStart = () => (fromPage = true)
    const onEnd = () => (fromPage = false)
    const onOver = (e: DragEvent) => {
      e.preventDefault()
      setDropping(hasFiles(e))
    }
    const onLeave = (e: DragEvent) => {
      // null when the pointer leaves the window rather than one element.
      if (e.relatedTarget === null) setDropping(false)
    }
    const onDrop = (e: DragEvent) => {
      e.preventDefault()
      setDropping(false)
      if (hasFiles(e)) addFiles.current(e.dataTransfer!.files)
      fromPage = false
    }
    window.addEventListener('dragstart', onStart)
    window.addEventListener('dragend', onEnd)
    window.addEventListener('dragover', onOver)
    window.addEventListener('dragleave', onLeave)
    window.addEventListener('drop', onDrop)
    return () => {
      window.removeEventListener('dragstart', onStart)
      window.removeEventListener('dragend', onEnd)
      window.removeEventListener('dragover', onOver)
      window.removeEventListener('dragleave', onLeave)
      window.removeEventListener('drop', onDrop)
    }
  }, [ready])

  if (!gallery) {
    return (
      <>
        <AppHeader />
        <main className="page">
          {loadFailed ? (
            <p>
              <ErrorMessage code={loadFailed} fallback="Couldn't load this gallery." />
            </p>
          ) : (
            <p className="muted">Loading…</p>
          )}
        </main>
      </>
    )
  }

  const url = `${window.location.origin}/g/${gallery.slug}`
  const expired = isExpired(gallery)
  const copyLink = expired ? null : () => copy('link', url)
  const count = photos.filter((p) => p.status === 'ready').length
  const picks = gallery.pickerCount > 0 ? `, picks from ${people(gallery.pickerCount)}` : ''
  const context: GalleryContext = {
    gallery,
    setGallery,
    photos,
    setPhotos,
    phone,
    choosePhotos: () => input.current?.click(),
    copyLink,
    linkCopied: copied('link'),
    headSlot,
    toolSlot,
  }

  return (
    <>
      <AppHeader />
      <main className="page">
        <div className="gallery-head">
          <div className="gallery-heading">
            <h1 className="page-title">{gallery.title}</h1>
            {expired && (
              <p className="muted">
                Expired. Clients see Not found. Set a new date in Settings; that gives the gallery a new link.
              </p>
            )}
            {/* A phone has Copy link at the bottom of the screen, and room here
                for the address only when copying it by hand is all that's left. */}
            {phone && (
              <p className="muted">
                {photoCount(count)}
                {picks}
              </p>
            )}
            {!expired && (!phone || copyFailed('link')) && (
              <p className="client-link">
                <a href={`/g/${gallery.slug}`} target="_blank" rel="noopener">
                  {url}
                </a>
                {!phone && (
                  <button type="button" className="text-button" onClick={() => copy('link', url)}>
                    {copied('link') ? 'Link copied' : 'Copy link'}
                  </button>
                )}
                {copyFailed('link') && (
                  <span className="muted" role="alert">
                    Couldn't copy. Select the link and copy it by hand.
                  </span>
                )}
              </p>
            )}
          </div>
          <div className="head-slot" ref={setHeadSlot} />
        </div>
        <div className="tab-row">
          <nav className="tabs" aria-label="Gallery">
            <NavLink to={`/galleries/${id}`} end>
              Photos
            </NavLink>
            <NavLink to={`/galleries/${id}/favorites`}>Favorites</NavLink>
            <NavLink to={`/galleries/${id}/settings`}>Settings</NavLink>
          </nav>
          <div className="tab-tools" ref={setToolSlot} />
        </div>
        <UploadLine rows={uploads.rows} onRetry={uploads.retry} onDismiss={uploads.dismiss} />
        <Outlet context={context} />
      </main>
      <input
        ref={input}
        type="file"
        hidden
        multiple
        accept="image/jpeg,image/png"
        aria-label="Choose photos"
        onChange={(e) => {
          if (e.target.files) uploads.add(e.target.files)
          e.target.value = ''
        }}
      />
      {dropping && (
        <div className="drop-veil" aria-hidden="true">
          Drop to add to {gallery.title}
        </div>
      )}
    </>
  )
}
