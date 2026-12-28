import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties, DragEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, errorCode, isTerminal } from '../api/client'
import type { Gallery, Photo } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import Wordmark from '../components/Wordmark'
import ThemeControl from '../components/ThemeControl'
import { copyText } from '../lib/clipboard'
import { runQueue, uploadPhoto } from '../lib/uploader'
import type { UploadState } from '../lib/uploader'
import { photoSrcset } from '../shared/photoSizes'

type Row = {
  key: number
  file: File
  progress: number
  outcome: 'uploading' | 'done' | { error: string }
}

const accepted = ['image/jpeg', 'image/png']
const MAX_BYTES = 200 << 20

const byPosition = (a: Photo, b: Photo) => a.position - b.position
let nextKey = 1

// auto lets the browser measure the tile itself. The rest is for browsers
// without it: the grid's row heights plus the usual stretch to fill a row.
const tileSizes = (ratio: number) =>
  `auto, (min-width: 640px) ${Math.round(ratio * 240)}px, ${Math.round(ratio * 160)}px`

export default function GalleryPage() {
  const { id = '' } = useParams()
  const [gallery, setGallery] = useState<Gallery | null>(null)
  const [photos, setPhotos] = useState<Photo[]>([])
  const [loadFailed, setLoadFailed] = useState<string | null>(null)
  const [rows, setRows] = useState<Row[]>([])
  const [dragging, setDragging] = useState(false)
  const [copied, setCopied] = useState(false)
  const [copyFailed, setCopyFailed] = useState(false)
  const [deleting, setDeleting] = useState<ReadonlySet<string>>(new Set())
  const [deleteErrors, setDeleteErrors] = useState<Record<string, string>>({})
  const [checking, setChecking] = useState<ReadonlySet<string>>(new Set())
  const [stillMissing, setStillMissing] = useState<ReadonlySet<string>>(new Set())
  const [checkErrors, setCheckErrors] = useState<Record<string, string>>({})
  const copyTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const input = useRef<HTMLInputElement>(null)
  const states = useRef(new Map<number, UploadState>())

  useEffect(() => {
    api.getGallery(id).then(
      (res) => {
        setGallery(res.gallery)
        setPhotos([...res.photos].sort(byPosition))
      },
      (err) => setLoadFailed(errorCode(err)),
    )
  }, [id])

  useEffect(() => () => clearTimeout(copyTimer.current), [])

  // A file dropped just outside the drop zone would otherwise navigate away and kill running uploads.
  useEffect(() => {
    const stop = (e: Event) => e.preventDefault()
    window.addEventListener('dragover', stop)
    window.addEventListener('drop', stop)
    return () => {
      window.removeEventListener('dragover', stop)
      window.removeEventListener('drop', stop)
    }
  }, [])

  const uploading = rows.some((r) => r.outcome === 'uploading')
  useEffect(() => {
    if (!uploading) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [uploading])

  const patch = useCallback((key: number, change: Partial<Row>) => {
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...change } : r)))
  }, [])

  const run = useCallback(
    async (row: Row, order?: { after: Promise<void>; release: () => void }) => {
      patch(row.key, { progress: 0, outcome: 'uploading' })
      // Kept across retries so finished steps (register, Drive, copies) are not repeated.
      const state = states.current.get(row.key) ?? {}
      states.current.set(row.key, state)
      try {
        const photo = await uploadPhoto(id, row.file, (progress) => patch(row.key, { progress }), {
          state,
          registerAfter: order?.after,
          onRegistered: order?.release,
        })
        setPhotos((ps) => [...ps, photo].sort(byPosition))
        states.current.delete(row.key)
        patch(row.key, { progress: 1, outcome: 'done' })
      } catch (err) {
        patch(row.key, { outcome: { error: errorCode(err) } })
      } finally {
        order?.release() // a failed file must not hold up the ones after it
      }
    },
    [id, patch],
  )

  function addFiles(list: FileList | File[]) {
    const files = Array.from(list).sort((a, b) => a.name.localeCompare(b.name))
    const added: Row[] = files.map((file) => ({
      key: nextKey++,
      file,
      progress: 0,
      outcome: !accepted.includes(file.type)
        ? { error: 'unsupported_type' }
        : file.size > MAX_BYTES
          ? { error: 'too_large' }
          : 'uploading',
    }))
    setRows((rs) => [...rs, ...added])
    // Registration (which fixes the photo's position) is chained in filename order;
    // resizing and Drive uploads still overlap across the lanes.
    let previous: Promise<void> = Promise.resolve()
    const queued = added
      .filter((r) => r.outcome === 'uploading')
      .map((row) => {
        const after = previous
        let release!: () => void
        previous = new Promise<void>((resolve) => (release = resolve))
        return { row, order: { after, release } }
      })
    void runQueue(queued, (q) => run(q.row, q.order), 3)
  }

  function copyLink(url: string) {
    const show = (ok: boolean) => {
      setCopied(ok)
      setCopyFailed(!ok)
      clearTimeout(copyTimer.current)
      copyTimer.current = setTimeout(() => (ok ? setCopied(false) : setCopyFailed(false)), ok ? 2000 : 6000)
    }
    copyText(url).then(
      () => show(true),
      () => show(false),
    )
  }

  async function deletePhoto(p: Photo) {
    if (!window.confirm(`Delete ${p.filename}? It moves to your Google Drive trash.`)) return
    setDeleting((d) => new Set(d).add(p.id))
    setDeleteErrors(({ [p.id]: _, ...rest }) => rest)
    try {
      await api.deletePhoto(p.id)
      setPhotos((ps) => ps.filter((x) => x.id !== p.id))
    } catch (err) {
      setDeleteErrors((es) => ({ ...es, [p.id]: errorCode(err) }))
    } finally {
      setDeleting((d) => {
        const next = new Set(d)
        next.delete(p.id)
        return next
      })
    }
  }

  async function checkAgain(p: Photo) {
    setChecking((c) => new Set(c).add(p.id))
    setCheckErrors(({ [p.id]: _, ...rest }) => rest)
    setStillMissing((m) => {
      const next = new Set(m)
      next.delete(p.id)
      return next
    })
    try {
      const fresh = await api.recheckPhoto(p.id)
      setPhotos((ps) => ps.map((x) => (x.id === p.id ? fresh : x)))
      if (fresh.status === 'missing') setStillMissing((m) => new Set(m).add(p.id))
    } catch (err) {
      setCheckErrors((es) => ({ ...es, [p.id]: errorCode(err) }))
    } finally {
      setChecking((c) => {
        const next = new Set(c)
        next.delete(p.id)
        return next
      })
    }
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    addFiles(e.dataTransfer.files)
  }

  if (loadFailed) return <main><p><ErrorMessage code={loadFailed} fallback="Couldn't load this gallery." /></p></main>
  if (!gallery) return <main><p>Loading…</p></main>

  const clientUrl = `${window.location.origin}/g/${gallery.slug}`
  const expired = gallery.expiresAt !== null && new Date(gallery.expiresAt).getTime() <= Date.now()

  return (
    <main>
      <header className="app-header">
        <Wordmark />
        <Link to="/galleries" className="back-link">All galleries</Link>
        <Link to={`/galleries/${id}/settings`}>Settings</Link>
        <Link to={`/galleries/${id}/favorites`}>Favorites</Link>
        <ThemeControl />
      </header>
      <div className="page">
      <h1 className="gallery-title">{gallery.title}</h1>
      {expired ? (
        <p className="client-link muted">Expired. Clients see Not found. Set a new date in Settings; that gives the gallery a new link.</p>
      ) : (
        <p className="client-link">
          <a href={`/g/${gallery.slug}`} target="_blank" rel="noopener">{clientUrl}</a>
          <button type="button" className="text-button" onClick={() => copyLink(clientUrl)}>
            {copied ? 'Link copied' : 'Copy link'}
          </button>
          {copyFailed && (
            <span className="muted" role="alert">
              Couldn't copy. Select the link and copy it by hand.
            </span>
          )}
        </p>
      )}
      <div
        className={dragging ? 'drop is-dragging' : 'drop'}
        onDragOver={(e) => {
          e.preventDefault()
          setDragging(true)
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={onDrop}
      >
        <p>Drop photos here, or</p>
        <input
          ref={input}
          type="file"
          multiple
          accept="image/jpeg,image/png"
          aria-label="Choose photos"
          id="choose-photos"
          onChange={(e) => {
            if (e.target.files) addFiles(e.target.files)
            e.target.value = ''
          }}
        />
        <label htmlFor="choose-photos">Choose photos</label>
      </div>
      {rows.length > 0 && (
        <ul className="uploads">
          {rows.map((r) => (
            <li key={r.key}>
              {r.file.name}{' '}
              {typeof r.outcome === 'string' ? (
                <>
                  <progress value={r.progress} max={1} aria-label={`Progress for ${r.file.name}`} />{' '}
                  {r.outcome === 'done' && <span className="upload-done">Done</span>}
                </>
              ) : (
                <>
                  <ErrorMessage code={r.outcome.error} />{' '}
                  {!isTerminal(r.outcome.error) && (
                    <button type="button" className="text-button" onClick={() => void run(r)}>Retry</button>
                  )}
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      <ul className="grid manage">
        {photos.map((p) => (
          <li key={p.id} style={{ '--r': p.width / p.height } as CSSProperties}>
            {p.status === 'missing' ? (
              // /img serves only ready photos, so a missing one keeps its shape without a broken image.
              <div className="photo-placeholder" role="img" aria-label={p.filename} />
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
            <div className="photo-meta">
              {p.status === 'missing' && (
                <>
                  <span className="photo-name">{p.filename}</span>
                  <span className="photo-missing">Missing from Drive</span>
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
                </>
              )}
              <button
                type="button"
                className="text-button"
                disabled={deleting.has(p.id)}
                onClick={() => void deletePhoto(p)}
              >
                Delete
              </button>
              {deleteErrors[p.id] && <ErrorMessage code={deleteErrors[p.id]} fallback="Couldn't delete. Please try again." />}
            </div>
          </li>
        ))}
        <li className="grid-end" aria-hidden="true" />
      </ul>
      </div>
    </main>
  )
}
