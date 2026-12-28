import { Link } from 'react-router-dom'
import ThemeControl from './ThemeControl'
import Wordmark from './Wordmark'

export default function PageHeader({ backTo, backLabel }: { backTo: string; backLabel: string }) {
  return (
    <header className="app-header">
      <Wordmark />
      <Link to={backTo} className="back-link">{backLabel}</Link>
      <ThemeControl />
    </header>
  )
}
