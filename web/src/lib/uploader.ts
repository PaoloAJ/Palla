import { api } from '../api/client'
import type { Photo, SizeName } from '../api/types'
import { uploadToDrive } from './driveUpload'
import { makeCopies } from './resize'

export async function uploadPhoto(
  galleryId: string,
  file: File,
  onProgress?: (fraction: number) => void,
): Promise<Photo> {
  const { width, height, takenAt, copies } = await makeCopies(file)
  const { photoId, uploadUrl } = await api.registerPhoto(galleryId, {
    filename: file.name,
    mime: file.type,
    bytes: file.size,
    width,
    height,
    ...(takenAt ? { takenAt } : {}),
  })
  // Original is ~90% of the work; the three copies and confirmation are the rest.
  const driveFileId = await uploadToDrive(uploadUrl, file, {
    onProgress: (sent, total) => onProgress?.((sent / total) * 0.9),
  })
  for (const size of ['s', 'm', 'l'] as SizeName[]) {
    await api.putSize(photoId, size, copies[size])
  }
  const photo = await api.completePhoto(photoId, driveFileId)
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
