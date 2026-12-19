import { afterEach, describe, expect, it, vi } from 'vitest'
import { uploadToDrive } from './driveUpload'

const opts = { chunkSize: 4, retryDelayMs: 0 }
const blob = new Blob(['0123456789'])

function resp(status: number, init: { range?: string; json?: unknown } = {}) {
  return new Response(init.json ? JSON.stringify(init.json) : null, {
    status,
    headers: init.range ? { Range: init.range } : {},
  })
}

function stubFetch(...steps: Array<Response | Error>) {
  const fn = vi.fn(async () => {
    const step = steps.shift()
    if (!step) throw new Error('unexpected fetch')
    if (step instanceof Error) throw step
    return step
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

const ranges = (fn: ReturnType<typeof stubFetch>) =>
  fn.mock.calls.map((c) => ((c as unknown[])[1] as RequestInit).headers as Record<string, string>).map((h) => h['Content-Range'])

afterEach(() => vi.unstubAllGlobals())

describe('uploadToDrive', () => {
  it('sends chunks until Drive returns the file id', async () => {
    const fn = stubFetch(resp(308, { range: 'bytes=0-3' }), resp(308, { range: 'bytes=0-7' }), resp(200, { json: { id: 'f1' } }))
    await expect(uploadToDrive('http://drive/u', blob, opts)).resolves.toBe('f1')
    expect(ranges(fn)).toEqual(['bytes 0-3/10', 'bytes 4-7/10', 'bytes 8-9/10'])
  })

  it('reports progress', async () => {
    stubFetch(resp(308, { range: 'bytes=0-3' }), resp(308, { range: 'bytes=0-7' }), resp(200, { json: { id: 'f1' } }))
    const onProgress = vi.fn()
    await uploadToDrive('http://drive/u', blob, { ...opts, onProgress })
    expect(onProgress.mock.calls).toEqual([[4, 10], [8, 10], [10, 10]])
  })

  it('queries status after a network error and resumes from the reported offset', async () => {
    const fn = stubFetch(
      resp(308, { range: 'bytes=0-3' }),
      new TypeError('network'),
      resp(308, { range: 'bytes=0-5' }),
      resp(200, { json: { id: 'f2' } }),
    )
    await expect(uploadToDrive('http://drive/u', blob, opts)).resolves.toBe('f2')
    expect(ranges(fn)).toEqual(['bytes 0-3/10', 'bytes 4-7/10', 'bytes */10', 'bytes 6-9/10'])
  })

  it('rejects on a non-308 error status', async () => {
    stubFetch(resp(403))
    await expect(uploadToDrive('http://drive/u', blob, opts)).rejects.toThrow(/403/)
  })

  it('rejects clearly on a malformed Range header instead of corrupting the offset', async () => {
    const fn = stubFetch(resp(308, { range: 'bytes=garbage' }))
    await expect(uploadToDrive('http://drive/u', blob, opts)).rejects.toThrow(/unparseable Range header/)
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('rejects immediately when the status query says the session expired', async () => {
    const fn = stubFetch(new TypeError('network'), resp(404))
    await expect(uploadToDrive('http://drive/u', blob, opts)).rejects.toThrow(/session expired or was rejected/)
    expect(fn).toHaveBeenCalledTimes(2)
  })

  it('treats 429 as retryable and resumes', async () => {
    const fn = stubFetch(resp(429), resp(308, { range: 'bytes=0-3' }), resp(308, { range: 'bytes=0-7' }), resp(200, { json: { id: 'f3' } }))
    await expect(uploadToDrive('http://drive/u', blob, opts)).resolves.toBe('f3')
    expect(ranges(fn)).toEqual(['bytes 0-3/10', 'bytes */10', 'bytes 4-7/10', 'bytes 8-9/10'])
  })

  it('gives up when Drive keeps answering 308 without advancing', async () => {
    const stuck = () => resp(308, { range: 'bytes=0-3' })
    // first chunk advances to 4, then every chunk and status query stays at 4
    const fn = stubFetch(stuck(), ...Array.from({ length: 20 }, stuck))
    await expect(uploadToDrive('http://drive/u', blob, { ...opts, maxRetries: 2 })).rejects.toThrow(/did not advance/)
    expect(fn.mock.calls.length).toBeLessThan(12)
  })
})
