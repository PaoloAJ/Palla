// Chunked upload into a Drive resumable session (session URL opened by the server).
const DEFAULT_CHUNK = 8 * 1024 * 1024 // must be a multiple of 256 KiB

export type DriveUploadOptions = {
  chunkSize?: number
  retryDelayMs?: number
  maxRetries?: number
  // Ask Drive how much of an existing session it already has before sending anything.
  resume?: boolean
  onProgress?: (sent: number, total: number) => void
}

// Thrown for terminal session failures (expired, rejected); retrying the same session cannot help.
export class FatalError extends Error {}

// 4xx will not get better by retrying, except 408 and 429 which Drive documents as retryable.
const isRetryable = (status: number) => status >= 500 || status === 408 || status === 429

// Last byte Drive has, from a Range header like "bytes=0-8388607". null = header absent.
function parseRange(range: string | null): number | null {
  if (range === null) return null
  const m = /^bytes=0-(\d+)$/.exec(range)
  if (!m) throw new FatalError(`unparseable Range header from Drive: ${range}`)
  return Number(m[1])
}

// Asks Drive how many bytes it has; returns the next offset to send, or the file id if done.
async function queryOffset(url: string, total: number): Promise<number | string> {
  const res = await fetch(url, { method: 'PUT', headers: { 'Content-Range': `bytes */${total}` } })
  if (res.status === 200 || res.status === 201) return ((await res.json()) as { id: string }).id
  if (res.status !== 308) {
    if (!isRetryable(res.status)) throw new FatalError(`upload session expired or was rejected (status query: ${res.status})`)
    throw new Error(`status query: ${res.status}`)
  }
  // No readable Range header: Drive has nothing yet, or the header isn't exposed
  // cross-origin. Restarting from 0 is safe either way.
  const last = parseRange(res.headers.get('Range'))
  return last === null ? 0 : last + 1
}

export async function uploadToDrive(url: string, file: Blob, opts: DriveUploadOptions = {}): Promise<string> {
  const { chunkSize = DEFAULT_CHUNK, retryDelayMs = 2000, maxRetries = 20, onProgress, resume = false } = opts
  let offset = 0
  if (resume) {
    const start = await queryOffset(url, file.size)
    if (typeof start === 'string') return start
    offset = start
  }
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
        const err = `chunk PUT: ${res.status} ${await res.text()}`
        throw isRetryable(res.status) ? new Error(err) : new FatalError(err)
      }
      const last = parseRange(res.headers.get('Range'))
      const next = last === null ? end : last + 1 // no readable Range: assume chunk accepted
      if (next <= offset) throw new Error(`Drive did not advance past byte ${offset}`)
      offset = next
      retries = 0 // only genuine progress resets the retry budget
      onProgress?.(offset, file.size)
    } catch (err) {
      if (err instanceof FatalError || ++retries > maxRetries) throw err
      await new Promise((r) => setTimeout(r, retryDelayMs))
      const next = await queryOffset(url, file.size).catch((e) => {
        if (e instanceof FatalError) throw e
        return offset
      })
      if (typeof next === 'string') return next
      offset = next
    }
  }
  const done = await queryOffset(url, file.size)
  if (typeof done === 'string') return done
  throw new Error('upload finished but Drive did not return a file id')
}
