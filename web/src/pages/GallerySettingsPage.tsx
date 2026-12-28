import { useEffect, useId, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { SettingsPatch } from '../api/client'
import type { Gallery, Photo } from '../api/types'
import ErrorMessage from '../components/ErrorMessage'
import PageHeader from '../components/PageHeader'

const pad = (n: number) => String(n).padStart(2, '0')

// expiresAt is the start of the day after the last open day, so show the day before it.
function lastOpenDay(expiresAt: string | null): string {
  if (!expiresAt) return ''
  const d = new Date(expiresAt)
  d.setDate(d.getDate() - 1)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

function localToday(): string {
  const d = new Date()
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

// "Open through that day" means closing at the start of the next local day.
function closingInstant(day: string): string {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y, m - 1, d + 1).toISOString()
}

export default function GallerySettingsPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const [gallery, setGallery] = useState<Gallery | null>(null)
  const [photos, setPhotos] = useState<Photo[]>([])
  const [loadFailed, setLoadFailed] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [password, setPassword] = useState('')
  const passwordHint = useId()
  // What the date field shows while typing; null means follow the saved expiry.
  const [dateDraft, setDateDraft] = useState<string | null>(null)
  const latest = useRef(0)
  const [linking, setLinking] = useState(false)
  // The slug on screen, to notice when a save gives the gallery a new one.
  const shownSlug = useRef('')
  const [rotated, setRotated] = useState(false)

  useEffect(() => {
    api.getGallery(id).then(
      (res) => {
        shownSlug.current = res.gallery.slug
        setGallery(res.gallery)
        setPhotos(res.photos.filter((p) => p.status === 'ready').sort((a, b) => a.position - b.position))
      },
      () => setLoadFailed(true),
    )
  }, [id])

  async function save(patch: SettingsPatch): Promise<boolean> {
    setError(null)
    const mine = ++latest.current
    try {
      const updated = await api.updateSettings(id, patch)
      // A newer save has started; its response is the one to show.
      if (mine !== latest.current) return false
      setRotated(updated.slug !== shownSlug.current)
      shownSlug.current = updated.slug
      setGallery(updated)
      return true
    } catch (err) {
      if (mine === latest.current) setError(errorCode(err))
      return false
    }
  }

  async function changeDate(value: string) {
    setDateDraft(value)
    // Browsers emit partial years (0002, 0020) while typing; only save a plausible full date.
    const m = /^(\d{4})-\d{2}-\d{2}$/.exec(value)
    if (!m || Number(m[1]) < 2000) return
    // Today or earlier closes the gallery, and a later date then gives it a new link.
    const today = localToday()
    const closes = value === today ? 'from midnight tonight' : 'right away'
    if (
      value <= today &&
      !window.confirm(
        `Clients will see Not found ${closes}, and opening the gallery again later gives it a new link. Save this date?`,
      )
    ) {
      setDateDraft(null)
      return
    }
    if (await save({ expiresAt: closingInstant(value) })) setDateDraft(null)
  }

  async function removeExpiry() {
    setDateDraft(null)
    await save({ expiresAt: null })
  }

  async function setPasswordClicked() {
    if (await save({ password })) setPassword('')
  }

  async function makeNewLink() {
    if (!window.confirm('The current link stops working right away. Make a new link?')) return
    setError(null)
    setLinking(true)
    // Outranks any save still in flight, so its older answer can't put the dead link back.
    const mine = ++latest.current
    try {
      const updated = await api.newLink(id)
      if (mine === latest.current) {
        setRotated(false)
        shownSlug.current = updated.slug
        setGallery(updated)
      }
    } catch (err) {
      if (mine === latest.current) setError(errorCode(err))
    } finally {
      setLinking(false)
    }
  }

  async function remove() {
    if (!window.confirm('Delete this gallery? Its photos move to your Google Drive trash.')) return
    setError(null)
    try {
      await api.deleteGallery(id)
    } catch (err) {
      setError(errorCode(err))
      return
    }
    navigate('/galleries')
  }

  const expired = gallery !== null && gallery.expiresAt !== null && new Date(gallery.expiresAt).getTime() <= Date.now()

  return (
    <>
      <PageHeader backTo={`/galleries/${id}`} backLabel="Back to gallery" />
      <main className="page settings">
        {!gallery && !loadFailed && <p className="muted">Loading…</p>}
        {loadFailed && <p role="alert">Couldn't load this gallery.</p>}
        {error && (
          <p>
            <ErrorMessage code={error} fallback="Couldn't save. Please try again." />
          </p>
        )}
        {gallery && (
          <>
            <h1 className="gallery-title">{gallery.title}</h1>

            <section className="settings-section">
              <h2>Password</h2>
              <p>{gallery.hasPassword ? 'This gallery has a password.' : 'No password.'}</p>
              <div className="settings-row">
                <label>
                  New password
                  <input
                    type="text"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    autoComplete="off"
                    aria-describedby={passwordHint}
                  />
                </label>
                <button type="button" className="text-button" disabled={password === ''} onClick={setPasswordClicked}>
                  Set password
                </button>
                <button type="button" className="text-button" onClick={() => save({ password: null })}>
                  Remove password
                </button>
              </div>
              <p id={passwordHint} className="muted field-hint">
                4 to 128 characters.
              </p>
            </section>

            <section className="settings-section">
              <h2>Expiry</h2>
              <div className="settings-row">
                <label>
                  Open until
                  <input
                    type="date"
                    min={localToday()}
                    value={dateDraft ?? lastOpenDay(gallery.expiresAt)}
                    onChange={(e) => changeDate(e.target.value)}
                  />
                </label>
                <button type="button" className="text-button" onClick={removeExpiry}>
                  Remove expiry
                </button>
              </div>
            </section>

            <section className="settings-section">
              <h2>Link</h2>
              <p>
                <a href={`/g/${gallery.slug}`} target="_blank" rel="noopener">
                  {`${window.location.origin}/g/${gallery.slug}`}
                </a>
                {expired && <span className="muted"> (expired)</span>}
              </p>
              {rotated && <p className="muted">This gallery has a new link.</p>}
              <div className="settings-row">
                <button type="button" className="text-button" disabled={linking} onClick={makeNewLink}>
                  Make a new link
                </button>
              </div>
              <p className="muted field-hint">The current link stops working right away.</p>
            </section>

            <section className="settings-section">
              <h2>Downloads</h2>
              <label className="check">
                <input
                  type="checkbox"
                  checked={gallery.downloads}
                  onChange={(e) => save({ downloads: e.target.checked })}
                />
                Let clients download photos
              </label>
            </section>

            <section className="settings-section">
              <h2>Cover</h2>
              <ul className="cover-picker">
                {photos.map((p) => (
                  <li key={p.id}>
                    <button
                      type="button"
                      aria-pressed={gallery.coverPhotoId === p.id}
                      aria-label="Use as cover"
                      onClick={() => save({ coverPhotoId: p.id })}
                    >
                      <img src={`/img/${p.id}/s`} alt={p.filename} loading="lazy" />
                    </button>
                  </li>
                ))}
              </ul>
            </section>

            <section className="settings-section">
              <h2>Delete gallery</h2>
              <button type="button" className="text-button danger" onClick={remove}>
                Delete gallery
              </button>
            </section>
          </>
        )}
      </main>
    </>
  )
}
