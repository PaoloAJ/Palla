import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { api, errorCode } from '../api/client'
import type { VisitorPicks } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import { copyNames, withoutExtension } from '../lib/filenames'
import { useCopy } from '../lib/useCopy'
import { photos as photoCount } from '../lib/wording'
import { photoSrcset } from '../shared/photoSizes'
import { useGallery } from './GalleryLayout'

const COPY_FAILED = "Couldn't copy. Select the filenames and copy them by hand."

// Who else picked a photo. One other person is named by the start of their
// email, unless two people here share it.
function sharedNote(visitors: VisitorPicks[], me: VisitorPicks, photoId: string): string | null {
  const others = visitors.filter((v) => v !== me && v.photos.some((p) => p.id === photoId))
  if (others.length === 0) return null
  if (others.length > 1) return `${others.length} others too`
  const local = (v: VisitorPicks) => v.email.split('@')[0]
  const name = local(others[0])
  return `${visitors.filter((v) => local(v) === name).length > 1 ? others[0].email : name} too`
}

// The Favorites tab: what each client picked.
export default function FavoritesPage() {
  const { gallery, photos, headSlot } = useGallery()
  const [visitors, setVisitors] = useState<VisitorPicks[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const { copy, copied, copyFailed } = useCopy()

  useEffect(() => {
    api.galleryFavorites(gallery.id).then(
      (res) => {
        setVisitors(res.visitors)
        // If this fails, the gallery list goes on saying there are new picks.
        if (res.lastPickAt) api.markPicksSeen(gallery.id, res.lastPickAt).catch(() => {})
      },
      (err) => setError(errorCode(err)),
    )
  }, [gallery.id])

  // Everyone's picks once each, in gallery order.
  const at = new Map(photos.map((p, i) => [p.id, i]))
  const all = [...new Map((visitors ?? []).flatMap((v) => v.photos).map((p) => [p.id, p])).values()].sort(
    (a, b) => (at.get(a.id) ?? Infinity) - (at.get(b.id) ?? Infinity),
  )
  const filenames = (list: { filename: string }[]) => copyNames(list.map((p) => p.filename))

  return (
    <>
      {headSlot &&
        visitors !== null &&
        visitors.length > 1 &&
        createPortal(
          <>
            <button type="button" className="button" onClick={() => copy('all', filenames(all))}>
              {copied('all') ? 'Copied' : `Copy all ${all.length} filenames`}
            </button>
            {copyFailed('all') && (
              <span className="muted" role="alert">
                {COPY_FAILED}
              </span>
            )}
          </>,
          headSlot,
        )}
      {error && (
        <p>
          <ErrorMessage code={error} fallback="Couldn't load favorites." />
        </p>
      )}
      {visitors === null && !error && <p className="muted">Loading…</p>}
      {visitors !== null && visitors.length === 0 && (
        <p className="muted">No favorites yet. When clients press the heart on a photo, it shows up here.</p>
      )}
      {visitors?.map((v) => (
        <section key={v.email} className="picks">
          <div className="picks-who">
            <h2>{v.email}</h2>
            <p className="muted">{photoCount(v.photos.length)}</p>
            <button type="button" className="text-button" onClick={() => copy(v.email, filenames(v.photos))}>
              {copied(v.email) ? 'Copied' : 'Copy filenames'}
            </button>
            {copyFailed(v.email) && (
              <p className="muted" role="alert">
                {COPY_FAILED}
              </p>
            )}
          </div>
          <ul className="picks-photos">
            {v.photos.map((p) => {
              // A photo added since this page opened isn't in the list yet, so
              // its shape isn't known.
              const known = photos[at.get(p.id) ?? -1]
              const [w, h] = known ? [known.width, known.height] : [1, 1]
              const note = sharedNote(visitors, v, p.id)
              return (
                <li key={p.id} style={{ '--r': w / h } as CSSProperties}>
                  <img
                    loading="lazy"
                    sizes={`auto, ${Math.round((w / h) * 200)}px`}
                    srcSet={known && photoSrcset(p.id, w, h, ['s', 't', 'm'])}
                    src={`/img/${p.id}/s`}
                    alt=""
                  />
                  <span className="photo-name">{withoutExtension(p.filename)}</span>
                  {note && <span className="picks-shared">{note}</span>}
                </li>
              )
            })}
          </ul>
        </section>
      ))}
    </>
  )
}
