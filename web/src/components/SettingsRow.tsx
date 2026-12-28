import type { ReactNode } from 'react'

type Props = { label: string; value: ReactNode; action?: ReactNode; children?: ReactNode }

// One setting: what it is, how it stands now, and the one thing to do about
// it. children is what opens below when that takes more than a press.
export default function SettingsRow({ label, value, action, children }: Props) {
  return (
    <section className="settings-row">
      <div className="settings-now">
        <div>
          <h2>{label}</h2>
          <div className="muted settings-value">{value}</div>
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}
