import { useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { VisitorPicks } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import PageHeader from '../components/PageHeader'
import { copyNames } from '../lib/filenames'

export default function FavoritesPage() {
  const { id = '' } = useParams()
  const [visitors, setVisitors] = useState<VisitorPicks[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [copied, setCopied] = useState<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  useEffect(() => {
    api.galleryFavorites(id).then(setVisitors, (err) => setError(errorCode(err)))
  }, [id])

  useEffect(() => () => clearTimeout(timer.current), [])

  function copy(v: VisitorPicks) {
    navigator.clipboard.writeText(copyNames(v.photos.map((p) => p.filename))).then(
      () => {
        setCopied(v.email)
        clearTimeout(timer.current)
        timer.current = setTimeout(() => setCopied(null), 2000)
      },
      () => {},
    )
  }

  return (
    <>
      <PageHeader backTo={`/galleries/${id}`} backLabel="Back to gallery" />
      <main className="page settings">
        <h1 className="gallery-title">Favorites</h1>
        {error && (
          <p>
            <ErrorMessage code={error} fallback="Couldn't load favorites." />
          </p>
        )}
        {visitors !== null && visitors.length === 0 && <p>No favorites yet.</p>}
        {visitors?.map((v) => (
          <section key={v.email} className="settings-section">
            <h2>{v.email}</h2>
            <p className="muted">{v.photos.length === 1 ? '1 photo' : `${v.photos.length} photos`}</p>
            <ul className="plain-list">
              {v.photos.map((p) => (
                <li key={p.id}>{p.filename}</li>
              ))}
            </ul>
            <button type="button" className="text-button" onClick={() => copy(v)}>
              Copy filenames
            </button>
            {copied === v.email && <span className="muted"> Copied.</span>}
          </section>
        ))}
      </main>
    </>
  )
}
