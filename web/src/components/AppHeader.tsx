import { Link, NavLink } from 'react-router-dom'
import ThemeControl from './ThemeControl'
import Wordmark from './Wordmark'

// The top of every page of the app. Signed out, there is nowhere to go yet.
export default function AppHeader({ signedIn = true }: { signedIn?: boolean }) {
  return (
    <header className="app-header">
      <Wordmark />
      {signedIn && <Link to="/galleries">Galleries</Link>}
      <ThemeControl />
      {signedIn && <NavLink to="/account">Account</NavLink>}
    </header>
  )
}
