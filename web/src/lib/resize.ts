import exifr from 'exifr'
import type { SizeName } from '../api/types'
import { SIZES, fitWithin } from '../shared/photoSizes'

// Fine detail is what suffers from compression, and only the large copy is
// looked at closely. internal/media/render.go has the same.
const quality = (size: SizeName) => (size === 'l' ? 0.9 : 0.82)

// The camera's wall clock, as the same digits with a Z. EXIF DateTimeOriginal
// has no zone, so converting it through a Date would shift it by the browser's
// offset. The server stores it as if it were UTC; any trailing offset is ignored.
async function readTakenAt(file: File): Promise<string | null> {
  try {
    const exif = await exifr.parse(file, { pick: ['DateTimeOriginal'], reviveValues: false })
    const raw = exif?.DateTimeOriginal
    if (typeof raw !== 'string') return null
    const m = /^(\d{4}):(\d{2}):(\d{2})[ T](\d{2}):(\d{2}):(\d{2})/.exec(raw.trim())
    if (!m) return null
    const [y, mo, d, h, mi, s] = m.slice(1).map(Number)
    // Round-trip through UTC to reject impossible values like month 13 or 0000:00:00.
    const check = new Date(Date.UTC(y, mo - 1, d, h, mi, s))
    if (y < 1 || check.getUTCFullYear() !== y || check.getUTCMonth() !== mo - 1 || check.getUTCDate() !== d ||
        check.getUTCHours() !== h || check.getUTCMinutes() !== mi || check.getUTCSeconds() !== s) return null
    return `${m[1]}-${m[2]}-${m[3]}T${m[4]}:${m[5]}:${m[6]}Z`
  } catch {
    return null
  }
}

// Some engines (older Safari) throw on the options argument; retry once without it.
async function decode(file: File): Promise<ImageBitmap> {
  try {
    return await createImageBitmap(file, { imageOrientation: 'from-image' })
  } catch (err) {
    if (err instanceof TypeError || err instanceof RangeError) return createImageBitmap(file)
    throw err
  }
}

export async function makeCopies(file: File): Promise<{
  width: number
  height: number
  takenAt: string | null
  copies: Record<SizeName, Blob>
}> {
  const takenAt = await readTakenAt(file)
  const bitmap = await decode(file)
  try {
    const copies = {} as Record<SizeName, Blob>
    for (const size of Object.keys(SIZES) as SizeName[]) {
      const { width, height } = fitWithin(bitmap.width, bitmap.height, SIZES[size])
      const canvas = new OffscreenCanvas(width, height)
      const ctx = canvas.getContext('2d')!
      // JPEG has no alpha; without this, transparent PNG pixels come out black.
      ctx.fillStyle = '#fff'
      ctx.fillRect(0, 0, width, height)
      // The default is the fastest setting, which leaves small copies jagged.
      ctx.imageSmoothingQuality = 'high'
      ctx.drawImage(bitmap, 0, 0, width, height)
      copies[size] = await canvas.convertToBlob({ type: 'image/jpeg', quality: quality(size) })
    }
    return { width: bitmap.width, height: bitmap.height, takenAt, copies }
  } finally {
    bitmap.close()
  }
}
