export const photos = (n: number) => (n === 1 ? '1 photo' : `${n} photos`)
export const people = (n: number) => (n === 1 ? '1 person' : `${n} people`)

// Names a few files, and counts the rest once there are too many to read.
export const names = (list: string[]) =>
  list.length <= 3 ? list.join(', ') : `${list.slice(0, 2).join(', ')} and ${list.length - 2} more`

// A GB is a billion bytes here, as on the server and in Google Drive.
function size(bytes: number): string {
  if (bytes < 1e9) return `${Math.ceil(bytes / 1e6)} MB`
  return `${(bytes / 1e9).toFixed(1).replace(/\.0$/, '')} GB`
}

export const storageUsed = ({ used, limit }: { used: number; limit: number }) =>
  limit > 0 ? `${size(used)} of ${size(limit)} used` : `${size(used)} used`
