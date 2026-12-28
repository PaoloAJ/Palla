import { useState } from 'react'
import type { CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { api, errorCode } from '../api/client'
import type { Photo } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import { runQueue } from '../lib/uploader'
import { names } from '../lib/wording'
import { photoSrcset } from '../shared/photoSizes'
import { useGallery } from './GalleryLayout'

// auto lets the browser measure the tile itself. The rest is for browsers
// without it: the grid's row heights plus the usual stretch to fill a row.
const tileSizes = (ratio: number) =>
  `auto, (min-width: 640px) ${Math.round(ratio * 300)}px, ${Math.round(ratio * 160)}px`

const without = <T,>(set: ReadonlySet<T>, item: T) => {
  const next = new Set(set)
  next.delete(item)
  return next
}

// The Photos tab: the grid, and choosing photos in it to delete or to use as
// the cover.
export default function GalleryPage() {
  const { gallery, setGallery, photos, setPhotos, phone, choosePhotos, copyLink, linkCopied, headSlot, toolSlot } =
    useGallery()
  const [selecting, setSelecting] = useState(false)
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [failure, setFailure] = useState<{ code: string; text: string } | null>(null)
  const [checking, setChecking] = useState<ReadonlySet<string>>(new Set())
  const [stillMissing, setStillMissing] = useState<ReadonlySet<string>>(new Set())
  const [checkErrors, setCheckErrors] = useState<Record<string, string>>({})

  const chosen = photos.filter((p) => selected.has(p.id))
  const canCover = chosen.length === 1 && chosen[0].status === 'ready'

  function toggleSelecting() {
    setSelecting(!selecting)
    setSelected(new Set())
    setNotice('')
    setFailure(null)
  }

  function finish(text: string) {
    setSelecting(false)
    setSelected(new Set())
    setNotice(text)
  }

  async function makeCover() {
    const [photo] = chosen
    setBusy(true)
    setFailure(null)
    try {
      setGallery(await api.updateSettings(gallery.id, { coverPhotoId: photo.id }))
      finish(`${photo.filename} is the cover now.`)
    } catch (err) {
      setFailure({ code: errorCode(err), text: "Couldn't change the cover. Please try again." })
    } finally {
      setBusy(false)
    }
  }

  async function deleteChosen() {
    const question =
      chosen.length === 1
        ? `Delete ${chosen[0].filename}? It moves to your Google Drive trash.`
        : `Delete ${chosen.length} photos? They move to your Google Drive trash.`
    if (!window.confirm(question)) return
    setBusy(true)
    setFailure(null)
    const results = await runQueue(
      chosen,
      async (p) => {
        await api.deletePhoto(p.id)
        setPhotos((ps) => ps.filter((x) => x.id !== p.id))
      },
      3,
    )
    setBusy(false)
    const failed = chosen.filter((_, i) => results[i].status === 'rejected')
    if (failed.length === 0) return finish('')
    // What is left is what's still selected, ready to try again.
    setSelected(new Set(failed.map((p) => p.id)))
    const first = results.find((r) => r.status === 'rejected') as PromiseRejectedResult
    setFailure({
      code: errorCode(first.reason),
      text: `Couldn't delete ${names(failed.map((p) => p.filename))}. Please try again.`,
    })
  }

  async function checkAgain(p: Photo) {
    setChecking((c) => new Set(c).add(p.id))
    setCheckErrors(({ [p.id]: _, ...rest }) => rest)
    setStillMissing((m) => without(m, p.id))
    try {
      const fresh = await api.recheckPhoto(p.id)
      setPhotos((ps) => ps.map((x) => (x.id === p.id ? fresh : x)))
      if (fresh.status === 'missing') setStillMissing((m) => new Set(m).add(p.id))
    } catch (err) {
      setCheckErrors((es) => ({ ...es, [p.id]: errorCode(err) }))
    } finally {
      setChecking((c) => without(c, p.id))
    }
  }

  const coverButton = (
    <button type="button" className="text-button" disabled={!canCover || busy} onClick={() => void makeCover()}>
      Use as cover
    </button>
  )
  const deleteButton = (
    <button
      type="button"
      className="text-button"
      disabled={chosen.length === 0 || busy}
      onClick={() => void deleteChosen()}
    >
      {phone && chosen.length > 0 ? `Delete ${chosen.length}` : 'Delete'}
    </button>
  )

  return (
    <>
      {headSlot &&
        !phone &&
        createPortal(
          <>
            <span className="muted">Drop photos anywhere, or</span>
            <button type="button" className="button" onClick={choosePhotos}>
              Add photos
            </button>
          </>,
          headSlot,
        )}
      {toolSlot &&
        (photos.length > 0 || selecting) &&
        createPortal(
          <>
            {/* On a phone the count is on the Delete button, where there's room. */}
            {selecting && (
              <span role="status" className={phone ? 'visually-hidden' : undefined}>
                {chosen.length} selected
              </span>
            )}
            {selecting && !phone && (
              <>
                {coverButton}
                {deleteButton}
              </>
            )}
            {/* One button throughout, so the keyboard keeps its place. */}
            <button type="button" className="text-button" onClick={toggleSelecting}>
              {selecting ? 'Done' : 'Select'}
            </button>
          </>,
          toolSlot,
        )}

      <p role="status" className="muted notice-line">
        {notice}
      </p>
      {failure && (
        <p className="notice-line">
          <ErrorMessage code={failure.code} fallback={failure.text} />
        </p>
      )}
      {photos.length === 0 && <p className="muted">No photos yet.</p>}
      <ul className="grid manage">
        {photos.map((p) => (
          <li key={p.id} style={{ '--r': p.width / p.height } as CSSProperties}>
            {p.status === 'missing' ? (
              // /img serves only ready photos, so a missing one keeps its shape
              // and says which photo is gone.
              <div className="photo-missing">
                <span className="photo-name">{p.filename}</span>
                <span>Missing from Drive</span>
                <button
                  type="button"
                  className="text-button"
                  disabled={checking.has(p.id)}
                  onClick={() => void checkAgain(p)}
                >
                  Check again
                </button>
                {stillMissing.has(p.id) && <span className="muted">Still missing from Drive.</span>}
                {checkErrors[p.id] && <ErrorMessage code={checkErrors[p.id]} fallback="Couldn't check. Please try again." />}
              </div>
            ) : (
              <img
                loading="lazy"
                sizes={tileSizes(p.width / p.height)}
                srcSet={photoSrcset(p.id, p.width, p.height, ['s', 't', 'm'])}
                src={`/img/${p.id}/s`}
                alt={p.filename}
                width={p.width}
                height={p.height}
              />
            )}
            {selecting && (
              <button
                type="button"
                className="pick"
                aria-pressed={selected.has(p.id)}
                aria-label={`Select ${p.filename}`}
                disabled={busy}
                onClick={() => setSelected((s) => (s.has(p.id) ? without(s, p.id) : new Set(s).add(p.id)))}
              />
            )}
          </li>
        ))}
        <li className="grid-end" aria-hidden="true" />
      </ul>

      {phone && (
        <div className="phone-bar">
          {selecting ? (
            <>
              {coverButton}
              {deleteButton}
            </>
          ) : (
            <>
              {copyLink && (
                <button type="button" onClick={copyLink}>
                  {linkCopied ? 'Link copied' : 'Copy link'}
                </button>
              )}
              <button type="button" className="button" onClick={choosePhotos}>
                Add photos
              </button>
            </>
          )}
        </div>
      )}
    </>
  )
}
