import { afterEach, describe, expect, it, vi } from 'vitest'
import { fitWithin, makeCopies } from './resize'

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
