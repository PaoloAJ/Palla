import type { Gallery } from '../api/types'

const pad = (n: number) => String(n).padStart(2, '0')
const dayString = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`

export const localToday = () => dayString(new Date())

// expiresAt is the start of the day after the last open day.
function lastOpenDate(expiresAt: string): Date {
  const d = new Date(expiresAt)
  d.setDate(d.getDate() - 1)
  return d
}

// The last open day as a date field wants it.
export const lastOpenDay = (expiresAt: string | null) => (expiresAt ? dayString(lastOpenDate(expiresAt)) : '')

// The last open day in words, with the year only when it is far enough away
// to be in doubt.
export function lastOpenDayName(expiresAt: string): string {
  const d = lastOpenDate(expiresAt)
  const days = Math.abs(d.getTime() - Date.now()) / 86_400_000
  const year = days < 300 ? undefined : 'numeric'
  return d.toLocaleDateString('en-US', { month: 'long', day: 'numeric', year })
}

// "Open through that day" means closing at the start of the next local day.
export function closingInstant(day: string): string {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y, m - 1, d + 1).toISOString()
}

export const isExpired = (g: Gallery) => g.expiresAt !== null && new Date(g.expiresAt).getTime() <= Date.now()
