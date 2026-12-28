import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import ErrorMessage from '../components/ErrorMessage'
import PageHeader from '../components/PageHeader'

export default function AccountPage() {
  const navigate = useNavigate()
  const [email, setEmail] = useState<string | null>(null)
  const [loadFailed, setLoadFailed] = useState(false)
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api.me().then(
      (me) => (me ? setEmail(me.email) : setError('unauthenticated')),
      () => setLoadFailed(true),
    )
  }, [])

  const matches = email !== null && typed.trim().toLowerCase() === email.toLowerCase()

  async function remove() {
    if (!matches || email === null) return
    setBusy(true)
    setError(null)
    try {
      await api.deleteAccount(typed.trim())
    } catch (err) {
      setError(errorCode(err))
      setBusy(false)
      return
    }
    navigate('/galleries')
  }

  return (
    <>
      <PageHeader backTo="/galleries" backLabel="All galleries" />
      <main className="page settings">
        <h1 className="gallery-title">Account</h1>
        {loadFailed && <p role="alert">Couldn't load your account.</p>}
        {error && (
          <p>
            <ErrorMessage code={error} fallback="Couldn't delete your account. Please try again." />
          </p>
        )}
        {email !== null && (
          <section className="settings-section">
            <p>{email}</p>
            <p>Deleting your account removes your galleries from Palla. Your photos stay in your Google Drive.</p>
            <div className="settings-row">
              <label>
                Type your email to confirm
                <input type="text" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" />
              </label>
              <button type="button" className="text-button danger" disabled={!matches || busy} onClick={remove}>
                Delete account
              </button>
            </div>
          </section>
        )}
      </main>
    </>
  )
}
