import { useCallback, useEffect, useRef, useState } from 'react'
import type { DragEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, errorCode, isTerminal } from '../api/client'
import type { Gallery, Photo } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import { runQueue, uploadPhoto } from '../lib/uploader'
import type { UploadState } from '../lib/uploader'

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

export default function GalleryPage() {
  const { id = '' } = useParams()
  const [gallery, setGallery] = useState<Gallery | null>(null)
  const [photos, setPhotos] = useState<Photo[]>([])
  const [loadFailed, setLoadFailed] = useState<string | null>(null)
  const [rows, setRows] = useState<Row[]>([])
  const [dragging, setDragging] = useState(false)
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

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    addFiles(e.dataTransfer.files)
  }

  if (loadFailed) return <main><p><ErrorMessage code={loadFailed} fallback="Couldn't load this gallery." /></p></main>
  if (!gallery) return <main><p>Loading…</p></main>

  return (
    <main>
      <p><Link to="/">All galleries</Link></p>
      <h1>{gallery.title}</h1>
      <div
        onDragOver={(e) => {
          e.preventDefault()
          setDragging(true)
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={onDrop}
        style={{ border: '2px dashed #999', padding: '1rem', background: dragging ? '#eee' : undefined }}
      >
        <p>Drop photos here, or</p>
        <input
          ref={input}
          type="file"
          multiple
          accept="image/jpeg,image/png"
          aria-label="Choose photos"
          onChange={(e) => {
            if (e.target.files) addFiles(e.target.files)
            e.target.value = ''
          }}
        />
      </div>
      {rows.length > 0 && (
        <ul>
          {rows.map((r) => (
            <li key={r.key}>
              {r.file.name}{' '}
              {typeof r.outcome === 'string' ? (
                <>
                  <progress value={r.progress} max={1} aria-label={`Progress for ${r.file.name}`} />{' '}
                  {r.outcome === 'done' && <span>Done</span>}
                </>
              ) : (
                <>
                  <ErrorMessage code={r.outcome.error} />{' '}
                  {!isTerminal(r.outcome.error) && (
                    <button onClick={() => void run(r)}>Retry</button>
                  )}
                </>
              )}
            </li>
          ))}
        </ul>
      )}
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 16 }}>
        {photos.map((p) => (
          <img
            key={p.id}
            src={`/img/${p.id}/s`}
            alt={p.filename}
            width={p.width}
            height={p.height}
            loading="lazy"
            style={{ height: 'auto', maxWidth: 200 }}
          />
        ))}
      </div>
    </main>
  )
}
