import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import exifr from 'exifr'
import { fitWithin, makeCopies } from './resize'

vi.mock('exifr', () => ({ default: { parse: vi.fn() } }))

describe('fitWithin', () => {
  it('scales a landscape image to the long edge', () => {
    expect(fitWithin(6000, 4000, 400)).toEqual({ width: 400, height: 267 })
  })
  it('scales a portrait image to the long edge', () => {
    expect(fitWithin(4000, 6000, 1600)).toEqual({ width: 1067, height: 1600 })
  })
  it('never upscales', () => {
    expect(fitWithin(300, 200, 400)).toEqual({ width: 300, height: 200 })
  })
  // A canvas with a zero edge can't be encoded, so a very thin panorama or
  // strip would fail to upload. The short edge never drops below 1px.
  it('keeps at least one pixel on the short edge', () => {
    expect(fitWithin(10000, 10, 400)).toEqual({ width: 400, height: 1 })
    expect(fitWithin(8, 20000, 1600)).toEqual({ width: 1, height: 1600 })
  })
})

describe('makeCopies', () => {
  afterEach(() => vi.unstubAllGlobals())

  function stubCanvas() {
    const fills: string[] = []
    vi.stubGlobal(
      'OffscreenCanvas',
      class {
        getContext() {
          const ops: string[] = []
          return {
            set fillStyle(v: string) {
              ops.push('fillStyle=' + v)
            },
            fillRect: () => ops.push('fillRect'),
            drawImage: () => {
              ops.push('drawImage')
              fills.push(ops.join(','))
            },
          }
        }
        convertToBlob = async () => new Blob(['j'], { type: 'image/jpeg' })
      },
    )
    return fills
  }

  it('retries without options when the engine rejects imageOrientation', async () => {
    stubCanvas()
    const bitmap = { width: 800, height: 600, close: vi.fn() }
    const create = vi.fn(async (_f: unknown, opts?: unknown) => {
      if (opts) throw new TypeError('unsupported option')
      return bitmap
    })
    vi.stubGlobal('createImageBitmap', create)
    const out = await makeCopies(new File(['x'], 'a.jpg', { type: 'image/jpeg' }))
    expect(create).toHaveBeenCalledTimes(2)
    expect(create.mock.calls[0][1]).toEqual({ imageOrientation: 'from-image' })
    expect(create.mock.calls[1]).toHaveLength(1)
    expect(out.width).toBe(800)
    expect(bitmap.close).toHaveBeenCalled()
  })

  it('does not swallow other errors from createImageBitmap', async () => {
    stubCanvas()
    vi.stubGlobal('createImageBitmap', vi.fn(async () => { throw new Error('corrupt') }))
    await expect(makeCopies(new File(['x'], 'a.jpg'))).rejects.toThrow('corrupt')
  })

  it('paints a white background before drawing', async () => {
    const fills = stubCanvas()
    vi.stubGlobal('createImageBitmap', vi.fn(async () => ({ width: 100, height: 100, close: vi.fn() })))
    await makeCopies(new File(['x'], 'a.png', { type: 'image/png' }))
    expect(fills).toHaveLength(3)
    for (const f of fills) expect(f).toBe('fillStyle=#fff,fillRect,drawImage')
  })
})

describe('takenAt', () => {
  const parse = vi.mocked(exifr.parse)
  beforeEach(() => {
    vi.stubGlobal('OffscreenCanvas', class {
      getContext() {
        return { fillRect: () => {}, drawImage: () => {}, set fillStyle(_v: string) {} }
      }
      convertToBlob = async () => new Blob(['j'], { type: 'image/jpeg' })
    })
    vi.stubGlobal('createImageBitmap', vi.fn(async () => ({ width: 10, height: 10, close: vi.fn() })))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    parse.mockReset()
  })

  const takenAt = async (raw: unknown) => {
    parse.mockResolvedValue(raw === undefined ? {} : { DateTimeOriginal: raw })
    return (await makeCopies(new File(['x'], 'a.jpg'))).takenAt
  }

  it('asks exifr for the raw string', async () => {
    await takenAt('2026:12:18 14:03:22')
    expect(parse).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ pick: ['DateTimeOriginal'], reviveValues: false }))
  })

  it('keeps the camera digits, whatever the zone of the browser', async () => {
    expect(await takenAt('2026:12:18 14:03:22')).toBe('2026-12-18T14:03:22Z')
  })

  it('ignores a trailing offset', async () => {
    expect(await takenAt('2026:12:18 14:03:22+09:00')).toBe('2026-12-18T14:03:22Z')
  })

  it('gives null when absent or malformed', async () => {
    expect(await takenAt(undefined)).toBeNull()
    expect(await takenAt('garbage')).toBeNull()
    expect(await takenAt('0000:00:00 00:00:00')).toBeNull()
    expect(await takenAt('2026:13:45 25:61:61')).toBeNull()
    expect(await takenAt(new Date())).toBeNull()
  })

  it('gives null when exifr throws', async () => {
    parse.mockRejectedValue(new Error('bad'))
    expect((await makeCopies(new File(['x'], 'a.jpg'))).takenAt).toBeNull()
  })
})
