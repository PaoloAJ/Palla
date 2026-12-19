import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import type { Me } from '../api/types'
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

  async function signOut() {
    await api.logout()
    setState({ status: 'ready', me: null })
  }

  return (
    <main>
      <h1>Palla</h1>
      {authError && <p role="alert">{authErrors[authError] ?? authErrors.sign_in_failed}</p>}
      {state.status === 'loading' && <p>Loading…</p>}
      {state.status === 'error' && <p role="alert">Couldn't reach the server.</p>}
      {state.status === 'ready' && state.me === null && <a href="/auth/google">Sign in with Google</a>}
      {state.status === 'ready' && state.me !== null && (
        <>
          <p>Signed in as {state.me.email}</p>
          <button onClick={signOut}>Sign out</button>
          <Dashboard />
        </>
      )}
    </main>
  )
}
