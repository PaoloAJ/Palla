import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import type { Me } from '../api/types'
import AppHeader from '../components/AppHeader'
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
  const authError = params.get('auth_error')

  useEffect(() => {
    api.me().then(
      (me) => setState({ status: 'ready', me }),
      () => setState({ status: 'error' }),
    )
  }, [])

  const me = state.status === 'ready' ? state.me : null

  return (
    <>
      <AppHeader signedIn={me !== null} />
      <main className="page">
        {authError && <p role="alert">{authErrors[authError] ?? authErrors.sign_in_failed}</p>}
        {state.status === 'loading' && <p className="muted">Loading…</p>}
        {state.status === 'error' && <p role="alert">Couldn't reach the server.</p>}
        {state.status === 'ready' && me === null && (
          <div className="sign-in">
            <h1 className="page-title">Your galleries</h1>
            <p>
              Palla is for photographers: upload your photos, then send clients a private gallery where they pick favorites and
              download. The originals stay in your own Google Drive.
            </p>
            <a className="button" href="/auth/google">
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
