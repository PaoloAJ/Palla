import { ApiError, api } from '../api/client'
import type { Photo, SizeName } from '../api/types'
import { FatalError, uploadToDrive } from './driveUpload'
import type { DriveUploadOptions } from './driveUpload'
import { SIZES } from '../shared/photoSizes'
import { makeCopies } from './resize'

// Everything a failed upload has already done, so Retry can pick up where it stopped.
export type UploadState = {
  prepared?: Awaited<ReturnType<typeof makeCopies>>
  photoId?: string
  uploadUrl?: string
  driveStarted?: boolean
  driveFileId?: string
  stored?: SizeName[]
}

export type UploadOptions = {
  // Photo order follows registration order: wait for this (ignoring its outcome) before registering.
  registerAfter?: Promise<unknown>
  onRegistered?: () => void
  state?: UploadState
  drive?: DriveUploadOptions
  retryDelayMs?: number
  attempts?: number
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

// Network errors and 5xx are worth another go; 4xx will not change.
async function withRetries<T>(fn: () => Promise<T>, attempts: number, delayMs: number): Promise<T> {
  for (let i = 1; ; i++) {
    try {
      return await fn()
    } catch (err) {
      const transient = !(err instanceof ApiError) || err.status >= 500
      if (!transient || i >= attempts) throw err
      await sleep(delayMs * i)
    }
  }
}

export async function uploadPhoto(
  galleryId: string,
  file: File,
  onProgress?: (fraction: number) => void,
  opts: UploadOptions = {},
): Promise<Photo> {
  const { state = {}, attempts = 3, retryDelayMs = 500 } = opts
  state.prepared ??= await makeCopies(file)
  const { width, height, takenAt, copies } = state.prepared

  async function register() {
    await Promise.resolve(opts.registerAfter).catch(() => {})
    const { photoId, uploadUrl } = await api.registerPhoto(galleryId, {
      filename: file.name,
      mime: file.type,
      bytes: file.size,
      width,
      height,
      ...(takenAt ? { takenAt } : {}),
      copyBytes: Object.values(copies).reduce((sum, blob) => sum + blob.size, 0),
    })
    Object.assign(state, { photoId, uploadUrl, driveStarted: false, driveFileId: undefined, stored: [] })
    opts.onRegistered?.()
  }

  // Original is ~90% of the work; the copies and confirmation are the rest.
  const sendOriginal = () => {
    const resume = state.driveStarted === true
    state.driveStarted = true
    return uploadToDrive(state.uploadUrl!, file, {
      ...opts.drive,
      resume,
      onProgress: (sent, total) => onProgress?.((sent / total) * 0.9),
    })
  }

  if (!state.photoId) await register()
  if (!state.driveFileId) {
    const resumed = state.driveStarted === true
    try {
      state.driveFileId = await sendOriginal()
    } catch (err) {
      // Only a dead session justifies a second registration (and a second Drive file).
      if (!(resumed && err instanceof FatalError)) throw err
      await register()
      state.driveFileId = await sendOriginal()
    }
  }
  const photoId = state.photoId!
  state.stored ??= []
  for (const size of Object.keys(SIZES) as SizeName[]) {
    if (state.stored.includes(size)) continue
    await withRetries(() => api.putSize(photoId, size, copies[size]), attempts, retryDelayMs)
    state.stored.push(size)
  }
  const photo = await withRetries(() => api.completePhoto(photoId, state.driveFileId!), attempts, retryDelayMs)
  onProgress?.(1)
  return photo
}

export async function runQueue<T, R>(
  items: T[],
  worker: (item: T) => Promise<R>,
  concurrency: number,
): Promise<PromiseSettledResult<R>[]> {
  const results = new Array<PromiseSettledResult<R>>(items.length)
  let next = 0
  async function lane() {
    while (next < items.length) {
      const i = next++
      try {
        results[i] = { status: 'fulfilled', value: await worker(items[i]) }
      } catch (reason) {
        results[i] = { status: 'rejected', reason }
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(concurrency, items.length) }, lane))
  return results
}
