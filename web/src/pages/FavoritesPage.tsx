import { useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { VisitorPicks } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import PageHeader from '../components/PageHeader'
import { copyText } from '../lib/clipboard'
import { copyNames } from '../lib/filenames'

export default function FavoritesPage() {
  const { id = '' } = useParams()
  const [visitors, setVisitors] = useState<VisitorPicks[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [copied, setCopied] = useState<{ email: string; ok: boolean } | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  useEffect(() => {
    api.galleryFavorites(id).then(setVisitors, (err) => setError(errorCode(err)))
  }, [id])

  useEffect(() => () => clearTimeout(timer.current), [])

  function copy(v: VisitorPicks) {
    const show = (ok: boolean) => {
      setCopied({ email: v.email, ok })
      clearTimeout(timer.current)
      timer.current = setTimeout(() => setCopied(null), ok ? 2000 : 6000)
    }
    copyText(copyNames(v.photos.map((p) => p.filename))).then(
      () => show(true),
      () => show(false),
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
        {visitors === null && !error && <p className="muted">Loading…</p>}
        {visitors !== null && visitors.length === 0 && <p>No favorites yet.</p>}
        {visitors?.map((v) => (
          <section key={v.email} className="settings-section">
            <h2>{v.email}</h2>
            <p className="muted">{v.photos.length === 1 ? '1 photo' : `${v.photos.length} photos`}</p>
            <ul className="plain-list selectable">
              {v.photos.map((p) => (
                <li key={p.id}>{p.filename}</li>
              ))}
            </ul>
            <button type="button" className="text-button" onClick={() => copy(v)}>
              Copy filenames
            </button>
            {copied?.email === v.email && (
              <span className="muted" role={copied.ok ? undefined : 'alert'}>
                {' '}
                {copied.ok ? 'Copied.' : "Couldn't copy. Select the filenames and copy them by hand."}
              </span>
            )}
          </section>
        ))}
      </main>
    </>
  )
}
