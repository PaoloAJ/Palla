import exifr from 'exifr'
import type { SizeName } from '../api/types'

export const SIZES: Record<SizeName, number> = { s: 400, m: 1600, l: 2560 }

export function fitWithin(w: number, h: number, longEdge: number): { width: number; height: number } {
  const scale = Math.min(1, longEdge / Math.max(w, h))
  // A zero edge can't be drawn or encoded; keep at least 1px.
  return { width: Math.max(1, Math.round(w * scale)), height: Math.max(1, Math.round(h * scale)) }
}

async function readTakenAt(file: File): Promise<string | null> {
  try {
    const exif = await exifr.parse(file, ['DateTimeOriginal'])
    const d = exif?.DateTimeOriginal
    return d instanceof Date && !Number.isNaN(d.getTime()) ? d.toISOString() : null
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
      ctx.drawImage(bitmap, 0, 0, width, height)
      copies[size] = await canvas.convertToBlob({ type: 'image/jpeg', quality: 0.82 })
    }
    return { width: bitmap.width, height: bitmap.height, takenAt, copies }
  } finally {
    bitmap.close()
  }
}
