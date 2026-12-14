// Throwaway spike page (M1 Task 9): proves the browser can upload straight into a
// Drive resumable session opened by the server. Only reachable at /dev/upload,
// and its API route only exists when DEV_ROUTES=1.
import { useState } from 'react'

const CHUNK = 8 * 1024 * 1024 // must be a multiple of 256 KiB

type Log = (line: string) => void

// Asks Drive how many bytes it has; returns the next offset to send, or the file id if done.
async function queryOffset(url: string, total: number, log: Log): Promise<number | string> {
  const res = await fetch(url, { method: 'PUT', headers: { 'Content-Range': `bytes */${total}` } })
  if (res.status === 200 || res.status === 201) return (await res.json()).id as string
  const range = res.headers.get('Range') // e.g. "bytes=0-8388607"
  if (!range) {
    // Either Drive has nothing yet, or the header isn't readable cross-origin.
    // The two can't be told apart here, so say so instead of guessing silently.
    log(`status query: ${res.status}, no readable Range header; restarting from byte 0`)
    return 0
  }
  return Number(range.split('-')[1]) + 1
}

async function upload(file: File, log: Log): Promise<string> {
  const start = await fetch('/api/dev/upload-session', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: file.name, mimeType: file.type || 'application/octet-stream', size: file.size }),
  })
  if (!start.ok) throw new Error(`upload-session: ${start.status} ${await start.text()}`)
  const { uploadUrl } = (await start.json()) as { uploadUrl: string }
  log('session opened')

  let offset = 0
  let retries = 0
  while (offset < file.size) {
    const end = Math.min(offset + CHUNK, file.size)
    try {
      const res = await fetch(uploadUrl, {
        method: 'PUT',
        headers: { 'Content-Range': `bytes ${offset}-${end - 1}/${file.size}` },
        body: file.slice(offset, end),
      })
      if (res.status === 200 || res.status === 201) return (await res.json()).id as string
      if (res.status !== 308) throw new Error(`chunk PUT: ${res.status} ${await res.text()}`)
      const range = res.headers.get('Range')
      if (!range) log('note: Range header not readable (not exposed via CORS); assuming chunk accepted')
      offset = range ? Number(range.split('-')[1]) + 1 : end
      retries = 0
      log(`sent ${offset} / ${file.size} bytes`)
    } catch (err) {
      if (++retries > 20) throw err
      log(`network error (${String(err)}); retry ${retries} in 2s`)
      await new Promise((r) => setTimeout(r, 2000))
      const next = await queryOffset(uploadUrl, file.size, log).catch(() => offset)
      if (typeof next === 'string') return next
      offset = next
      log(`resuming at byte ${offset}`)
    }
  }
  const done = await queryOffset(uploadUrl, file.size, log)
  if (typeof done === 'string') return done
  throw new Error('upload finished but Drive did not return a file id')
}

export default function DevUpload() {
  const [lines, setLines] = useState<string[]>([])
  const log: Log = (line) => setLines((l) => [...l, `${new Date().toLocaleTimeString()}  ${line}`])

  async function onPick(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    if (!file) return
    setLines([])
    const t0 = performance.now()
    log(`uploading ${file.name} (${(file.size / 1e6).toFixed(1)} MB)`)
    try {
      const id = await upload(file, log)
      log(`DONE: Drive file id ${id} in ${((performance.now() - t0) / 1000).toFixed(1)}s`)
    } catch (err) {
      log(`FAILED: ${String(err)}`)
    }
  }

  return (
    <main>
      <h1>Dev: direct upload to Drive</h1>
      <input type="file" onChange={onPick} />
      <pre>{lines.join('\n')}</pre>
    </main>
  )
}
