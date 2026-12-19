import { Link } from 'react-router-dom'
import ThemeControl from './ThemeControl'

export default function PageHeader({ backTo, backLabel }: { backTo: string; backLabel: string }) {
  return (
    <header className="app-header">
      <Link to={backTo} className="back-link">{backLabel}</Link>
      <ThemeControl />
    </header>
  )
}
