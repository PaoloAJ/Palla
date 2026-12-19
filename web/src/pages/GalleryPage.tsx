import { useCallback, useEffect, useRef, useState } from 'react'
import type { DragEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api } from '../api/client'
import type { Gallery, Photo } from '../api/types'
import ErrorMessage, { errorCode } from '../components/ErrorMessage'
import { runQueue, uploadPhoto } from '../lib/uploader'

type Row = {
  key: number
  file: File
  progress: number
  outcome: 'uploading' | 'done' | { error: string }
}

const accepted = ['image/jpeg', 'image/png']
let nextKey = 1

export default function GalleryPage() {
  const { id = '' } = useParams()
  const [gallery, setGallery] = useState<Gallery | null>(null)
  const [photos, setPhotos] = useState<Photo[]>([])
  const [loadFailed, setLoadFailed] = useState(false)
  const [rows, setRows] = useState<Row[]>([])
  const [dragging, setDragging] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    api.getGallery(id).then(
      (res) => {
        setGallery(res.gallery)
        setPhotos(res.photos)
      },
      () => setLoadFailed(true),
    )
  }, [id])

  const patch = useCallback((key: number, change: Partial<Row>) => {
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...change } : r)))
  }, [])

  const run = useCallback(
    async (row: Row) => {
      patch(row.key, { progress: 0, outcome: 'uploading' })
      try {
        const photo = await uploadPhoto(id, row.file, (progress) => patch(row.key, { progress }))
        setPhotos((ps) => [...ps, photo])
        patch(row.key, { progress: 1, outcome: 'done' })
      } catch (err) {
        patch(row.key, { outcome: { error: errorCode(err) } })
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
      outcome: accepted.includes(file.type) ? 'uploading' : { error: 'unsupported_type' },
    }))
    setRows((rs) => [...rs, ...added])
    void runQueue(
      added.filter((r) => r.outcome === 'uploading'),
      run,
      3,
    )
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    addFiles(e.dataTransfer.files)
  }

  if (loadFailed) return <main><p role="alert">Couldn't load this gallery.</p></main>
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
                  {!['storage_full', 'reconnect_required', 'unsupported_type', 'too_large'].includes(r.outcome.error) && (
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
