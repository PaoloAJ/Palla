import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { makeCopies } from './resize'
import { runQueue, uploadPhoto } from './uploader'
import type { UploadState } from './uploader'

vi.mock('./resize', () => ({
  makeCopies: vi.fn(async () => ({
    width: 6000,
    height: 4000,
    takenAt: '2024-05-01T10:00:00.000Z',
    copies: { s: new Blob(['s']), t: new Blob(['t']), m: new Blob(['m']), l: new Blob(['l']) },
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
      'PUT /api/photos/p1/sizes/t',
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
      copyBytes: 4,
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

const jpg = (name: string) => new File(['abc'], name, { type: 'image/jpeg' })
const copiesFor = () => ({
  width: 6000,
  height: 4000,
  takenAt: null,
  copies: { s: new Blob(['s']), t: new Blob(['t']), m: new Blob(['m']), l: new Blob(['l']) },
})

describe('uploadPhoto ordering', () => {
  it('registers in the order given even when an earlier file resizes later', async () => {
    const registered: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit) => {
        if (url === '/api/galleries/g1/photos') {
          const name = (JSON.parse(init.body as string) as { filename: string }).filename
          registered.push(name)
          return json(201, { photoId: 'id-' + name, uploadUrl: 'http://drive/' + name })
        }
        if (url.startsWith('http://drive/')) return json(200, { id: 'drv' })
        if (url.includes('/sizes/')) return json(204)
        return json(200, photo)
      }),
    )
    let releaseA!: () => void
    vi.mocked(makeCopies)
      .mockImplementationOnce(() => new Promise((r) => (releaseA = () => r(copiesFor()))))
      .mockImplementationOnce(async () => copiesFor())
    let aRegistered!: () => void
    const aDone = new Promise<void>((r) => (aRegistered = r))
    const a = uploadPhoto('g1', jpg('a.jpg'), undefined, { onRegistered: aRegistered })
    const b = uploadPhoto('g1', jpg('b.jpg'), undefined, { registerAfter: aDone })
    await new Promise((r) => setTimeout(r, 20))
    expect(registered).toEqual([]) // b is resized but waits for a
    releaseA()
    await Promise.all([a, b])
    expect(registered).toEqual(['a.jpg', 'b.jpg'])
  })

  it('does not wait forever when the earlier file was rejected', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/galleries/g1/photos') return json(201, { photoId: 'p1', uploadUrl: 'http://drive/u' })
        if (url === 'http://drive/u') return json(200, { id: 'drv1' })
        if (url.includes('/sizes/')) return json(204)
        return json(200, photo)
      }),
    )
    await expect(
      uploadPhoto('g1', jpg('b.jpg'), undefined, { registerAfter: Promise.reject(new Error('earlier failed')) }),
    ).resolves.toEqual(photo)
  })
})

describe('uploadPhoto retry', () => {
  type Script = { sizeFail?: Record<string, number[]>; completeStatuses?: number[]; driveStatuses?: number[]; statusQuery?: number }
  function stub(script: Script = {}) {
    const log: string[] = []
    let regCount = 0
    const sizeAttempts: Record<string, number> = {}
    const completeStatuses = [...(script.completeStatuses ?? [])]
    const driveStatuses = [...(script.driveStatuses ?? [])]
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit) => {
        const range = (init.headers as Record<string, string> | undefined)?.['Content-Range']
        log.push(`${init.method} ${url}${range ? ' ' + range : ''}`)
        if (url === '/api/galleries/g1/photos') {
          regCount++
          return json(201, { photoId: 'p1', uploadUrl: 'http://drive/u' + regCount })
        }
        if (url.startsWith('http://drive/')) {
          if (range?.startsWith('bytes */')) {
            if (script.statusQuery) return json(script.statusQuery)
            return new Response(null, { status: 308 })
          }
          const status = driveStatuses.shift() ?? 200
          return status === 200 ? json(200, { id: 'drv1' }) : json(status, {})
        }
        const m = /\/sizes\/(\w)$/.exec(url)
        if (m) {
          const n = (sizeAttempts[m[1]] = (sizeAttempts[m[1]] ?? 0) + 1)
          const fail = script.sizeFail?.[m[1]]?.[n - 1]
          return fail ? json(fail, { error: 'x' }) : json(204)
        }
        const st = completeStatuses.shift() ?? 200
        return st === 200 ? json(200, photo) : json(st, { error: 'x' })
      }),
    )
    return log
  }
  const fast = { retryDelayMs: 0 }

  it('after a putSize failure, retry skips register and Drive and only does what is left', async () => {
    const log = stub({ sizeFail: { m: [400] } })
    const state: UploadState = {}
    const err = await uploadPhoto('g1', jpg('a.jpg'), undefined, { state, ...fast }).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    log.length = 0
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, { state, ...fast })).resolves.toEqual(photo)
    expect(log).toEqual(['PUT /api/photos/p1/sizes/m', 'PUT /api/photos/p1/sizes/l', 'POST /api/photos/p1/complete'])
  })

  it('retries a transient 502 on complete without surfacing it', async () => {
    const log = stub({ completeStatuses: [502, 200] })
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, fast)).resolves.toEqual(photo)
    expect(log.filter((l) => l.endsWith('/complete'))).toHaveLength(2)
  })

  it('retries a transient 5xx on putSize', async () => {
    const log = stub({ sizeFail: { s: [503] } })
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, fast)).resolves.toEqual(photo)
    expect(log.filter((l) => l.endsWith('/sizes/s'))).toHaveLength(2)
  })

  it('does not retry a 4xx on putSize', async () => {
    const log = stub({ sizeFail: { s: [400, 400, 400] } })
    const err = await uploadPhoto('g1', jpg('a.jpg'), undefined, fast).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(log.filter((l) => l.endsWith('/sizes/s'))).toHaveLength(1)
  })

  it('gives up after bounded attempts on a persistent 5xx', async () => {
    const log = stub({ completeStatuses: [500, 500, 500, 500, 500] })
    const err = await uploadPhoto('g1', jpg('a.jpg'), undefined, fast).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(log.filter((l) => l.endsWith('/complete'))).toHaveLength(3)
  })

  it('resumes the same Drive session after a Drive failure instead of registering again', async () => {
    const log = stub({ driveStatuses: [500] })
    const state: UploadState = {}
    const drive = { maxRetries: 0, retryDelayMs: 0 }
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, { state, drive, ...fast })).rejects.toThrow()
    log.length = 0
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, { state, drive, ...fast })).resolves.toEqual(photo)
    expect(log.filter((l) => l.startsWith('POST /api/galleries'))).toHaveLength(0)
    expect(log[0]).toBe('PUT http://drive/u1 bytes */3')
  })

  it('registers again only when the Drive session has expired', async () => {
    const log = stub({ driveStatuses: [500], statusQuery: 404 })
    const state: UploadState = {}
    const drive = { maxRetries: 0, retryDelayMs: 0 }
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, { state, drive, ...fast })).rejects.toThrow()
    log.length = 0
    await expect(uploadPhoto('g1', jpg('a.jpg'), undefined, { state, drive, ...fast })).resolves.toEqual(photo)
    expect(log).toContain('POST /api/galleries/g1/photos')
    expect(log).toContain('PUT http://drive/u2 bytes 0-2/3')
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
