import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import type { Me } from '../api/types'
import ThemeControl from '../components/ThemeControl'
import Wordmark from '../components/Wordmark'
import Dashboard from './Dashboard'

const authErrors: Record<string, string> = {
  access_denied: 'Sign-in was cancelled.',
  no_refresh_token: "Google didn't grant offline access. Please try again.",
  sign_in_failed: 'Sign-in failed. Please try again.',
  google_error: 'Google returned an error. Please try again.',
  drive_access_required:
    'Palla needs access to Google Drive to store your photos. Please sign in again and allow Drive access.',
}

type State = { status: 'loading' } | { status: 'ready'; me: Me | null } | { status: 'error' }

export default function Home() {
  const [params] = useSearchParams()
  const [state, setState] = useState<State>({ status: 'loading' })
  const [signOutFailed, setSignOutFailed] = useState(false)
  const authError = params.get('auth_error')

  useEffect(() => {
    api.me().then(
      (me) => setState({ status: 'ready', me }),
      () => setState({ status: 'error' }),
    )
  }, [])

  async function signOut() {
    try {
      await api.logout()
    } catch {
      setSignOutFailed(true)
      return
    }
    setSignOutFailed(false)
    setState({ status: 'ready', me: null })
  }

  const me = state.status === 'ready' ? state.me : null

  return (
    <>
      <header className="app-header">
        <h1><Wordmark /></h1>
        {me !== null && (
          <>
            <p className="app-header-user">Signed in as {me.email}</p>
            <Link to="/account">Account</Link>
            <button className="text-button" onClick={signOut}>
              Sign out
            </button>
          </>
        )}
        <ThemeControl />
      </header>
      <main className="page">
        {authError && <p role="alert">{authErrors[authError] ?? authErrors.sign_in_failed}</p>}
        {signOutFailed && <p role="alert">Couldn't sign out. Please try again.</p>}
        {state.status === 'loading' && <p>Loading…</p>}
        {state.status === 'error' && <p role="alert">Couldn't reach the server.</p>}
        {state.status === 'ready' && me === null && (
          <div className="sign-in">
            <p>
              Palla is for photographers: upload your photos, then send clients a private gallery where they pick favorites and
              download. The originals stay in your own Google Drive.
            </p>
            <a className="sign-in-button" href="/auth/google">
              Sign in with Google
            </a>
            <a href="/privacy">Privacy policy</a>
          </div>
        )}
        {me !== null && <Dashboard />}
      </main>
    </>
  )
}
