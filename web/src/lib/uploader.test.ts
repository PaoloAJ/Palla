import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { runQueue, uploadPhoto } from './uploader'

vi.mock('./resize', () => ({
  makeCopies: vi.fn(async () => ({
    width: 6000,
    height: 4000,
    takenAt: '2024-05-01T10:00:00.000Z',
    copies: { s: new Blob(['s']), m: new Blob(['m']), l: new Blob(['l']) },
  })),
}))

const photo = { id: 'p1', filename: 'a.jpg', width: 6000, height: 4000, takenAt: null, position: 0 }
const json = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status })

let calls: string[]
beforeEach(() => {
  calls = []
})
afterEach(() => vi.unstubAllGlobals())

describe('uploadPhoto', () => {
  it('registers, uploads original to Drive, uploads copies, then completes', async () => {
    const bodies: Record<string, unknown> = {}
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit) => {
        const key = `${init.method} ${url}`
        calls.push(key)
        if (typeof init.body === 'string') bodies[key] = JSON.parse(init.body)
        if (url === '/api/galleries/g1/photos') return json(201, { photoId: 'p1', uploadUrl: 'http://drive/u' })
        if (url === 'http://drive/u') return json(200, { id: 'drv1' })
        if (url.includes('/sizes/')) return json(204)
        if (url === '/api/photos/p1/complete') return json(200, photo)
        throw new Error('unexpected ' + key)
      }),
    )
    const file = new File(['abc'], 'a.jpg', { type: 'image/jpeg' })
    const progress = vi.fn()
    await expect(uploadPhoto('g1', file, progress)).resolves.toEqual(photo)
    expect(calls).toEqual([
      'POST /api/galleries/g1/photos',
      'PUT http://drive/u',
      'PUT /api/photos/p1/sizes/s',
      'PUT /api/photos/p1/sizes/m',
      'PUT /api/photos/p1/sizes/l',
      'POST /api/photos/p1/complete',
    ])
    expect(bodies['POST /api/galleries/g1/photos']).toEqual({
      filename: 'a.jpg',
      mime: 'image/jpeg',
      bytes: 3,
      width: 6000,
      height: 4000,
      takenAt: '2024-05-01T10:00:00.000Z',
    })
    expect(bodies['POST /api/photos/p1/complete']).toEqual({ driveFileId: 'drv1' })
    expect(progress).toHaveBeenLastCalledWith(1)
  })

  it('rejects with the server error code and never touches Drive', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        calls.push(url)
        return json(507, { error: 'storage_full' })
      }),
    )
    const err = await uploadPhoto('g1', new File(['abc'], 'a.jpg', { type: 'image/jpeg' })).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.code).toBe('storage_full')
    expect(calls).toEqual(['/api/galleries/g1/photos'])
  })
})

describe('runQueue', () => {
  it('limits concurrency, survives rejections and keeps input order', async () => {
    let inFlight = 0
    let max = 0
    const results = await runQueue(
      [1, 2, 3, 4, 5, 6],
      async (n) => {
        inFlight++
        max = Math.max(max, inFlight)
        await new Promise((r) => setTimeout(r, 5 * (7 - n)))
        inFlight--
        if (n === 2) throw new Error('boom')
        return n * 10
      },
      3,
    )
    expect(max).toBe(3)
    expect(results.map((r) => r.status)).toEqual(['fulfilled', 'rejected', 'fulfilled', 'fulfilled', 'fulfilled', 'fulfilled'])
    expect(results.map((r) => (r.status === 'fulfilled' ? r.value : null))).toEqual([10, null, 30, 40, 50, 60])
  })
})
