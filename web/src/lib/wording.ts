export const photos = (n: number) => (n === 1 ? '1 photo' : `${n} photos`)
export const people = (n: number) => (n === 1 ? '1 person' : `${n} people`)

// Names a few files, and counts the rest once there are too many to read.
export const names = (list: string[]) =>
  list.length <= 3 ? list.join(', ') : `${list.slice(0, 2).join(', ')} and ${list.length - 2} more`

// A GB is a billion bytes here, as on the server and in Google Drive.
export function size(bytes: number): string {
  const mb = Math.ceil(bytes / 1e6)
  return mb < 1000 ? `${mb} MB` : `${(bytes / 1e9).toFixed(1).replace(/\.0$/, '')} GB`
}

// Roughly what the web copies of one photo take, as on the landing page
// (internal/clientpage/landing.go).
const PHOTO_COPIES = 1.25e6

export function storageUsed({ used, limit }: { used: number; limit: number }): string {
  if (limit === 0) return `${size(used)} used. Your account has no limit`
  const left = Math.max(0, Math.floor((limit - used) / PHOTO_COPIES))
  const about = left.toLocaleString('en-US', { maximumSignificantDigits: 2 })
  const room = left === 0 ? 'no room for more photos' : `room for about ${about} more ${left === 1 ? 'photo' : 'photos'}`
  return `${size(used)} of ${size(limit)} used, with ${room}`
}
