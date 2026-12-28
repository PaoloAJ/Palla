import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, errorCode } from '../api/client'
import type { Me } from '../api/types'
import AppHeader from '../components/AppHeader'
import ErrorMessage from '../components/ErrorMessage'
import SettingsRow from '../components/SettingsRow'
import { storageUsed } from '../lib/wording'

export default function AccountPage() {
  const navigate = useNavigate()
  const [email, setEmail] = useState<string | null>(null)
  const [storage, setStorage] = useState<Me['storage']>()
  const [loadFailed, setLoadFailed] = useState(false)
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [signOutFailed, setSignOutFailed] = useState(false)

  useEffect(() => {
    api.me().then(
      (me) => {
        if (!me) return setError('unauthenticated')
        setEmail(me.email)
        setStorage(me.storage)
      },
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

  async function signOut() {
    setSignOutFailed(false)
    try {
      await api.logout()
    } catch {
      setSignOutFailed(true)
      return
    }
    navigate('/galleries')
  }

  return (
    <>
      <AppHeader />
      <main className="page settings">
        <h1 className="page-title">Account</h1>
        {signOutFailed && <p role="alert">Couldn't sign out. Please try again.</p>}
        {loadFailed && <p role="alert">Couldn't load your account.</p>}
        {error && (
          <p>
            <ErrorMessage code={error} fallback="Couldn't delete your account. Please try again." />
          </p>
        )}
        {email !== null && (
          <>
            <SettingsRow
              label="Signed in as"
              value={email}
              action={
                <button type="button" className="text-button" onClick={() => void signOut()}>
                  Sign out
                </button>
              }
            />
            {storage && (
              <SettingsRow
                label="Storage"
                value={`${storageUsed(storage)}. Your originals are in your Google Drive and don't count.`}
              />
            )}
            <SettingsRow
              label="Privacy"
              value="What Palla keeps, and why"
              action={
                <a className="text-link" href="/privacy">
                  Privacy policy
                </a>
              }
            />
            <SettingsRow
              label="Delete your account"
              value="Deleting your account removes your galleries from Palla. Your photos stay in your Google Drive."
            >
              <div className="settings-form">
                <label>
                  Type your email to confirm
                  <input type="text" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" />
                </label>
                <button type="button" className="text-button danger" disabled={!matches || busy} onClick={remove}>
                  Delete account
                </button>
              </div>
            </SettingsRow>
          </>
        )}
      </main>
    </>
  )
}
