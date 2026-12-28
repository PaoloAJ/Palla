import { useCallback, useEffect, useRef, useState } from 'react'
import { errorCode } from '../api/client'
import type { Photo } from '../api/types'
import { runQueue, uploadPhoto } from './uploader'
import type { UploadState } from './uploader'

export type Upload = {
  key: number
  file: File
  progress: number
  outcome: 'uploading' | 'done' | { error: string }
}

const accepted = ['image/jpeg', 'image/png']
const MAX_BYTES = 200 << 20
let nextKey = 1

// Uploads files to a gallery and hands each finished photo to onPhoto.
export function useUploads(galleryId: string, onPhoto: (photo: Photo) => void) {
  const [rows, setRows] = useState<Upload[]>([])
  const states = useRef(new Map<number, UploadState>())

  const uploading = rows.some((r) => r.outcome === 'uploading')
  useEffect(() => {
    if (!uploading) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [uploading])

  // Once everything has settled, "3 photos added" stays for a moment; failed
  // files stay until they are dealt with.
  const settled = !uploading && rows.some((r) => r.outcome === 'done')
  useEffect(() => {
    if (!settled) return
    const t = setTimeout(() => setRows((rs) => rs.filter((r) => r.outcome !== 'done')), 6000)
    return () => clearTimeout(t)
  }, [settled])

  const patch = useCallback((key: number, change: Partial<Upload>) => {
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...change } : r)))
  }, [])

  async function run(row: Upload, order?: { after: Promise<void>; release: () => void }) {
    patch(row.key, { progress: 0, outcome: 'uploading' })
    // Kept across retries so finished steps (register, Drive, copies) are not repeated.
    const state = states.current.get(row.key) ?? {}
    states.current.set(row.key, state)
    try {
      const photo = await uploadPhoto(galleryId, row.file, (progress) => patch(row.key, { progress }), {
        state,
        registerAfter: order?.after,
        onRegistered: order?.release,
      })
      onPhoto(photo)
      states.current.delete(row.key)
      patch(row.key, { progress: 1, outcome: 'done' })
    } catch (err) {
      patch(row.key, { outcome: { error: errorCode(err) } })
    } finally {
      order?.release() // a failed file must not hold up the ones after it
    }
  }

  // Registration, which fixes a photo's position, is chained in the order
  // given; resizing and Drive uploads still overlap across the lanes.
  function start(list: Upload[]) {
    let previous: Promise<void> = Promise.resolve()
    const queued = list.map((row) => {
      const after = previous
      let release!: () => void
      previous = new Promise<void>((resolve) => (release = resolve))
      return { row, order: { after, release } }
    })
    void runQueue(queued, (q) => run(q.row, q.order), 3)
  }

  function add(list: FileList | File[]) {
    const files = Array.from(list).sort((a, b) => a.name.localeCompare(b.name))
    const added: Upload[] = files.map((file) => ({
      key: nextKey++,
      file,
      progress: 0,
      outcome: !accepted.includes(file.type)
        ? { error: 'unsupported_type' }
        : file.size > MAX_BYTES
          ? { error: 'too_large' }
          : 'uploading',
    }))
    // A finished batch no longer counts toward the new one.
    setRows((rs) => [...(rs.some((r) => r.outcome === 'uploading') ? rs : rs.filter((r) => r.outcome !== 'done')), ...added])
    start(added.filter((r) => r.outcome === 'uploading'))
  }

  function retry(list: Upload[]) {
    const keys = new Set(list.map((r) => r.key))
    setRows((rs) => rs.map((r) => (keys.has(r.key) ? { ...r, progress: 0, outcome: 'uploading' } : r)))
    start(list)
  }

  function dismiss(list: Upload[]) {
    const keys = new Set(list.map((r) => r.key))
    for (const k of keys) states.current.delete(k)
    setRows((rs) => rs.filter((r) => !keys.has(r.key)))
  }

  return { rows, add, retry, dismiss }
}
