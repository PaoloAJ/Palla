import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import type { Me } from '../api/types'
import AppHeader from '../components/AppHeader'
import SignIn from '../components/SignIn'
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
  const signedOut = state.status === 'ready' && me === null
  const message = authError && (authErrors[authError] ?? authErrors.sign_in_failed)

  return (
    <>
      <AppHeader signedIn={me !== null} />
      <main className="page">
        {state.status === 'loading' && <p className="muted">Loading…</p>}
        {state.status !== 'loading' && !signedOut && message && <p role="alert">{message}</p>}
        {state.status === 'error' && <p role="alert">Couldn't reach the server.</p>}
        {signedOut && <SignIn message={message} driveLeftOff={authError === 'drive_access_required'} />}
        {me !== null && <Dashboard />}
      </main>
    </>
  )
}
