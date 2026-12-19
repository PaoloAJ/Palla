// Chunked upload into a Drive resumable session (session URL opened by the server).
const DEFAULT_CHUNK = 8 * 1024 * 1024 // must be a multiple of 256 KiB

export type DriveUploadOptions = {
  chunkSize?: number
  retryDelayMs?: number
  maxRetries?: number
  onProgress?: (sent: number, total: number) => void
}

// Asks Drive how many bytes it has; returns the next offset to send, or the file id if done.
async function queryOffset(url: string, total: number): Promise<number | string> {
  const res = await fetch(url, { method: 'PUT', headers: { 'Content-Range': `bytes */${total}` } })
  if (res.status === 200 || res.status === 201) return ((await res.json()) as { id: string }).id
  const range = res.headers.get('Range') // e.g. "bytes=0-8388607"
  // No readable Range header: Drive has nothing yet, or the header isn't exposed
  // cross-origin. Restarting from 0 is safe either way.
  return range ? Number(range.split('-')[1]) + 1 : 0
}

class FatalError extends Error {}

export async function uploadToDrive(url: string, file: Blob, opts: DriveUploadOptions = {}): Promise<string> {
  const { chunkSize = DEFAULT_CHUNK, retryDelayMs = 2000, maxRetries = 20, onProgress } = opts
  let offset = 0
  let retries = 0
  while (offset < file.size) {
    const end = Math.min(offset + chunkSize, file.size)
    try {
      const res = await fetch(url, {
        method: 'PUT',
        headers: { 'Content-Range': `bytes ${offset}-${end - 1}/${file.size}` },
        body: file.slice(offset, end),
      })
      if (res.status === 200 || res.status === 201) {
        onProgress?.(file.size, file.size)
        return ((await res.json()) as { id: string }).id
      }
      if (res.status !== 308) {
        const err = new Error(`chunk PUT: ${res.status} ${await res.text()}`)
        // 4xx will not get better by retrying; 5xx and network errors may.
        if (res.status < 500) throw new FatalError(err.message)
        throw err
      }
      const range = res.headers.get('Range')
      offset = range ? Number(range.split('-')[1]) + 1 : end // no readable Range: assume chunk accepted
      retries = 0
      onProgress?.(offset, file.size)
    } catch (err) {
      if (err instanceof FatalError || ++retries > maxRetries) throw err
      await new Promise((r) => setTimeout(r, retryDelayMs))
      const next = await queryOffset(url, file.size).catch(() => offset)
      if (typeof next === 'string') return next
      offset = next
    }
  }
  const done = await queryOffset(url, file.size)
  if (typeof done === 'string') return done
  throw new Error('upload finished but Drive did not return a file id')
}
