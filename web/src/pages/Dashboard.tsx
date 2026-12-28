import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { Gallery } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import { isExpired, lastOpenDayName } from '../lib/expiry'
import { hasNewPicks } from '../lib/seenPicks'
import { usePhone } from '../lib/usePhone'
import { people, photos } from '../lib/wording'
import { photoSrcset } from '../shared/photoSizes'

// A cover's shape isn't known here, so it counts as a portrait, the narrowest
// its copies are likely to be. A landscape cover may load one size too large.
const coverSrcset = (id: string) => photoSrcset(id, 4000, 6000, ['s', 't', 'm'])

// The line under a gallery's title: how many photos it has, and the most useful
// other thing to know about it. A phone has room for one of the two.
function summary(g: Gallery, short: boolean): string {
  if (g.photoCount === 0) return 'Empty'
  const note = isExpired(g)
    ? 'closed'
    : g.pickerCount > 0
      ? `picks from ${people(g.pickerCount)}`
      : g.expiresAt
        ? `open until ${lastOpenDayName(g.expiresAt)}`
        : null
  if (!short) return `${photos(g.photoCount)}, ${note ?? 'no picks yet'}`
  return note ? note[0].toUpperCase() + note.slice(1) : photos(g.photoCount)
}

export default function Dashboard() {
  const navigate = useNavigate()
  const phone = usePhone()
  const [naming, setNaming] = useState(false)
  const [galleries, setGalleries] = useState<Gallery[] | null>(null)
  const [loadFailed, setLoadFailed] = useState(false)
  const [title, setTitle] = useState('')
  const [creating, setCreating] = useState(false)
  const [createError, setCreateError] = useState<string | null>(null)

  useEffect(() => {
    api.listGalleries().then(setGalleries, () => setLoadFailed(true))
  }, [])

  async function create(e: FormEvent) {
    e.preventDefault()
    if (!title.trim()) return
    setCreating(true)
    setCreateError(null)
    try {
      const g = await api.createGallery(title.trim())
      navigate(`/galleries/${g.id}`)
    } catch (err) {
      setCreateError(errorCode(err))
      setCreating(false)
    }
  }

  const newButton = !naming && (
    <button type="button" className="button" onClick={() => setNaming(true)}>
      New gallery
    </button>
  )

  return (
    <>
      <div className="list-head">
        <h1 className="page-title">Galleries</h1>
        {!phone && newButton}
        {naming && (
          <form className="create-form" onSubmit={create}>
            <label htmlFor="gallery-name">Name it</label>
            <input
              id="gallery-name"
              autoFocus
              autoComplete="off"
              placeholder="Client or place"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
            />
            <button type="submit" className="button" disabled={creating}>
              Create
            </button>
            <button type="button" className="text-button quiet" disabled={creating} onClick={() => setNaming(false)}>
              Cancel
            </button>
          </form>
        )}
      </div>
      {createError && (
        <p>
          <ErrorMessage code={createError} fallback="Couldn't create the gallery." />
        </p>
      )}
      {loadFailed && <p role="alert">Couldn't load your galleries.</p>}
      {galleries !== null && galleries.length === 0 && (
        <p className="muted">No galleries yet. Make one, add photos, and send your client the link.</p>
      )}
      {galleries !== null && galleries.length > 0 && (
        <ul className="covers">
          {galleries.map((g) => (
            <li key={g.id}>
              <Link to={`/galleries/${g.id}`}>
                {g.coverPhotoId ? (
                  <img
                    className="cover"
                    loading="lazy"
                    sizes="auto, (min-width: 640px) 480px, 50vw"
                    srcSet={coverSrcset(g.coverPhotoId)}
                    src={`/img/${g.coverPhotoId}/s`}
                    alt=""
                  />
                ) : (
                  <span className="cover cover-empty">Add the first photos</span>
                )}
                <span className="cover-title">{g.title}</span>
                <span className="cover-count">{summary(g, phone)}</span>
                {hasNewPicks(g.id, g.lastPickAt) && <span className="cover-new">New picks</span>}
              </Link>
            </li>
          ))}
        </ul>
      )}
      {phone && !naming && <div className="phone-bar">{newButton}</div>}
    </>
  )
}
