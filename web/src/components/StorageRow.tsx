import { useState } from 'react'
import { Link } from 'react-router-dom'
import type { Storage } from '../api/types'
import { size, storageUsed } from '../lib/wording'
import SettingsRow from './SettingsRow'

const FEW = 5

const percent = (part: number, whole: number) => `${Math.min(100, (part / whole) * 100)}%`

// How full the account is, and which galleries fill it. The bars repeat what
// the text says, so a screen reader skips them.
export default function StorageRow({ storage }: { storage: Storage }) {
  const [all, setAll] = useState(false)
  const { used, limit, galleries } = storage
  return (
    <SettingsRow
      label="Storage"
      value={`${storageUsed(storage)}. Your originals are in your Google Drive and don't count.`}
    >
      {limit > 0 && (
        <div className="storage-total" aria-hidden="true">
          <div style={{ width: percent(used, limit) }} />
        </div>
      )}
      {galleries.length > 0 && (
        <ul className="storage-list">
          {(all ? galleries : galleries.slice(0, FEW)).map((g) => (
            <li key={g.id}>
              <Link to={`/galleries/${g.id}`}>{g.title}</Link>
              <span className="muted">{size(g.used)}</span>
              <div className="storage-bar" aria-hidden="true">
                <div style={{ width: percent(g.used, galleries[0].used) }} />
              </div>
            </li>
          ))}
        </ul>
      )}
      {galleries.length > FEW && (
        <button type="button" className="text-button storage-more" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? 'Show fewer' : `Show all ${galleries.length} galleries`}
        </button>
      )}
    </SettingsRow>
  )
}
