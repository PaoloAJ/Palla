import { useId, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { SettingsPatch } from '../api/client'
import ErrorMessage from '../components/ErrorMessage'
import SettingsRow from '../components/SettingsRow'
import { closingInstant, isExpired, lastOpenDay, lastOpenDayName, localToday } from '../lib/expiry'
import { useGallery } from './GalleryLayout'

type Panel = 'password' | 'expiry' | 'cover'

// The Settings tab.
export default function GallerySettingsPage() {
  const { gallery, setGallery, photos } = useGallery()
  const id = gallery.id
  const navigate = useNavigate()
  const [open, setOpen] = useState<Panel | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [password, setPassword] = useState('')
  const passwordHint = useId()
  // What the date field shows while typing; null means follow the saved expiry.
  const [dateDraft, setDateDraft] = useState<string | null>(null)
  const latest = useRef(0)
  const [linking, setLinking] = useState(false)
  // The slug on screen, to notice when a save gives the gallery a new one.
  const shownSlug = useRef(gallery.slug)
  const [rotated, setRotated] = useState(false)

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

  async function submitPassword(e: FormEvent) {
    e.preventDefault()
    if (await save({ password })) toggle('password')
  }

  async function removePassword() {
    if (await save({ password: null })) toggle('password')
  }

  function toggle(panel: Panel) {
    setOpen((now) => (now === panel ? null : panel))
    setPassword('')
    setDateDraft(null)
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

  const expired = isExpired(gallery)
  const ready = photos.filter((p) => p.status === 'ready')
  // The same choice the server makes for the link preview.
  const cover = ready.find((p) => p.id === gallery.coverPhotoId) ?? ready[0]
  const url = `${window.location.origin}/g/${gallery.slug}`

  return (
    <div className="settings">
      {error && (
        <p>
          <ErrorMessage code={error} fallback="Couldn't save. Please try again." />
        </p>
      )}

      <SettingsRow
        label="Password"
        value={gallery.hasPassword ? 'Clients need it to open the link' : 'Anyone with the link can open it'}
        action={
          <button
            type="button"
            className="text-button"
            aria-label={open === 'password' ? undefined : gallery.hasPassword ? 'Change the password' : 'Add a password'}
            aria-expanded={open === 'password'}
            onClick={() => toggle('password')}
          >
            {open === 'password' ? 'Cancel' : gallery.hasPassword ? 'Change' : 'Add'}
          </button>
        }
      >
        {open === 'password' && (
          <form className="settings-form" onSubmit={submitPassword}>
            <label>
              New password
              <input
                type="text"
                autoFocus
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="off"
                aria-describedby={passwordHint}
              />
            </label>
            <button type="submit" className="text-button" disabled={password === ''}>
              Set password
            </button>
            {gallery.hasPassword && (
              <button type="button" className="text-button" onClick={() => void removePassword()}>
                Remove password
              </button>
            )}
            <p id={passwordHint} className="muted">
              4 to 128 characters.
            </p>
          </form>
        )}
      </SettingsRow>

      <SettingsRow
        label="Open until"
        value={
          gallery.expiresAt === null
            ? 'No end date'
            : expired
              ? `Closed after ${lastOpenDayName(gallery.expiresAt)}`
              : lastOpenDayName(gallery.expiresAt)
        }
        action={
          <button
            type="button"
            className="text-button"
            aria-label={open !== 'expiry' && gallery.expiresAt ? 'Change the end date' : undefined}
            aria-expanded={open === 'expiry'}
            onClick={() => toggle('expiry')}
          >
            {open === 'expiry' ? 'Done' : gallery.expiresAt ? 'Change' : 'Set a date'}
          </button>
        }
      >
        {open === 'expiry' && (
          <div className="settings-form">
            <label>
              Last day
              <input
                type="date"
                autoFocus
                min={localToday()}
                value={dateDraft ?? lastOpenDay(gallery.expiresAt)}
                onChange={(e) => void changeDate(e.target.value)}
              />
            </label>
            {gallery.expiresAt && (
              <button type="button" className="text-button" onClick={() => void removeExpiry()}>
                Remove the end date
              </button>
            )}
          </div>
        )}
      </SettingsRow>

      <SettingsRow
        label="Downloads"
        value={gallery.downloads ? 'Clients can save the originals' : "Clients can't save the originals"}
        action={
          <button
            type="button"
            className="text-button"
            aria-label={gallery.downloads ? 'Turn off downloads' : 'Turn on downloads'}
            onClick={() => void save({ downloads: !gallery.downloads })}
          >
            {gallery.downloads ? 'Turn off' : 'Turn on'}
          </button>
        }
      />

      <SettingsRow
        label="Cover"
        value={cover ? 'The photo clients see when you send the link' : 'Add photos to have a cover'}
        action={
          cover && (
            <button
              type="button"
              className="cover-now"
              aria-label="Change the cover"
              aria-expanded={open === 'cover'}
              onClick={() => toggle('cover')}
            >
              <img src={`/img/${cover.id}/s`} alt="" />
            </button>
          )
        }
      >
        {open === 'cover' && (
          <ul className="cover-picker">
            {ready.map((p) => (
              <li key={p.id}>
                <button
                  type="button"
                  aria-pressed={cover?.id === p.id}
                  aria-label={`Use ${p.filename} as cover`}
                  onClick={() => void save({ coverPhotoId: p.id })}
                >
                  <img src={`/img/${p.id}/s`} alt="" loading="lazy" />
                </button>
              </li>
            ))}
          </ul>
        )}
      </SettingsRow>

      <SettingsRow
        label="Link"
        value={
          <>
            <a href={`/g/${gallery.slug}`} target="_blank" rel="noopener">
              {url}
            </a>
            {expired && ' (expired)'}
            {rotated && <p role="status">This gallery has a new link.</p>}
          </>
        }
        action={
          <button
            type="button"
            className="text-button"
            aria-label="Replace the link"
            disabled={linking}
            onClick={() => void makeNewLink()}
          >
            Replace
          </button>
        }
      />

      <button type="button" className="text-button danger" onClick={() => void remove()}>
        Delete this gallery
      </button>
    </div>
  )
}
