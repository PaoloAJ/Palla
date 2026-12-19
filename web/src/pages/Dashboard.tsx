import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api/client'
import type { Gallery } from '../api/types'
import ErrorMessage, { errorCode } from '../components/ErrorMessage'

export default function Dashboard() {
  const navigate = useNavigate()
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

  return (
    <section>
      <h2>Galleries</h2>
      <form onSubmit={create}>
        <label>
          Title <input value={title} onChange={(e) => setTitle(e.target.value)} />
        </label>{' '}
        <button type="submit" disabled={creating}>
          Create gallery
        </button>
      </form>
      {createError && (
        <p>
          <ErrorMessage code={createError} fallback="Couldn't create the gallery." />
        </p>
      )}
      {loadFailed && <p role="alert">Couldn't load your galleries.</p>}
      {galleries !== null && galleries.length === 0 && <p>No galleries yet.</p>}
      {galleries !== null && galleries.length > 0 && (
        <ul>
          {galleries.map((g) => (
            <li key={g.id}>
              <Link to={`/galleries/${g.id}`}>
                {g.title} ({g.photoCount})
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
