import { beforeEach, expect, test, vi } from 'vitest'
import { initFavorites } from './favorites'

const SLUG = 'abcdefghjkmn'

function page(visitor: boolean, pressed: string[] = []) {
  const li = (id: string, n: number) =>
    `<li><a href="/img/${id}/l" data-photo="${id}"></a>` +
    `<button type="button" class="heart" data-photo="${id}" aria-pressed="${pressed.includes(id)}" aria-label="Favorite photo ${n}" hidden></button></li>`
  document.body.innerHTML = `
<header><button type="button" class="fav-filter" aria-pressed="false" hidden><span>${pressed.length}</span><span> favorites</span></button></header>
<main data-slug="${SLUG}"${visitor ? ' data-visitor="true"' : ''}>
<ul class="grid" id="photos">${li('p1', 1)}${li('p2', 2)}${li('p3', 3)}<li class="grid-end"></li></ul>
</main>
<dialog class="join"><form method="dialog">
<label for="join-email">Your email</label><input id="join-email" type="email" name="email" required>
<p>Enter your email to save favorites. Ana will see which photos you picked.</p>
<p class="join-error" role="alert" hidden>Enter a valid email address.</p>
<button type="submit">Save</button><button type="button" class="join-cancel">Cancel</button>
</form></dialog>`
}

const heart = (id: string) => document.querySelector<HTMLButtonElement>(`.heart[data-photo="${id}"]`)!
const filter = () => document.querySelector<HTMLButtonElement>('.fav-filter')!
const dialog = () => document.querySelector<HTMLDialogElement>('dialog.join')!
const flush = () => new Promise((r) => setTimeout(r, 0))
const res = (status: number, body?: unknown) =>
  Promise.resolve(new Response(body === undefined ? null : JSON.stringify(body), { status }))

function submit(email: string) {
  document.querySelector<HTMLInputElement>('dialog.join input')!.value = email
  dialog().querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
}

beforeEach(() => {
  document.body.innerHTML = ''
})

test('reveals hearts and filter when JS runs', () => {
  page(true)
  expect(heart('p1').hidden).toBe(true)
  initFavorites(document, vi.fn())
  expect(heart('p1').hidden).toBe(false)
  expect(heart('p3').hidden).toBe(false)
  expect(filter().hidden).toBe(false)
})

test('first heart opens the email dialog, then saves the favorite', async () => {
  page(false)
  const fetchImpl = vi.fn((url: string, init?: RequestInit) =>
    init?.method === 'POST' ? res(200, { email: 'ana@example.com', favorites: [] }) : res(204),
  )
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  heart('p2').click()
  expect(dialog().hasAttribute('open')).toBe(true)
  expect(fetchImpl).not.toHaveBeenCalled()

  submit('ana@example.com')
  await flush()
  const [join, put] = fetchImpl.mock.calls
  expect(join[0]).toBe(`/g/${SLUG}/visitor`)
  expect(join[1]).toMatchObject({ method: 'POST', headers: { 'Content-Type': 'application/json' } })
  expect(JSON.parse(join[1]!.body as string)).toEqual({ email: 'ana@example.com' })
  expect(put[0]).toBe(`/g/${SLUG}/favorites/p2`)
  expect(put[1]).toMatchObject({ method: 'PUT' })
  expect(heart('p2').getAttribute('aria-pressed')).toBe('true')
  expect(filter().textContent).toBe('1 favorite')
  expect(dialog().hasAttribute('open')).toBe(false)
})

test('toggles off with DELETE and updates the count', async () => {
  page(true, ['p1', 'p2'])
  const fetchImpl = vi.fn(() => res(204))
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  expect(filter().textContent).toBe('2 favorites')
  heart('p1').click()
  expect(heart('p1').getAttribute('aria-pressed')).toBe('false')
  expect(filter().textContent).toBe('1 favorite')
  await flush()
  expect(fetchImpl).toHaveBeenCalledWith(`/g/${SLUG}/favorites/p1`, expect.objectContaining({ method: 'DELETE' }))
  heart('p3').click()
  await flush()
  expect(fetchImpl).toHaveBeenLastCalledWith(`/g/${SLUG}/favorites/p3`, expect.objectContaining({ method: 'PUT' }))
  expect(filter().textContent).toBe('2 favorites')
})

test('reverts aria-pressed when the request fails', async () => {
  page(true, ['p1'])
  const fetchImpl = vi.fn(() => res(500, { error: 'internal' }))
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  heart('p2').click()
  expect(heart('p2').getAttribute('aria-pressed')).toBe('true')
  await flush()
  expect(heart('p2').getAttribute('aria-pressed')).toBe('false')
  expect(filter().textContent).toBe('1 favorite')

  fetchImpl.mockImplementation(() => Promise.reject(new Error('offline')))
  heart('p1').click()
  await flush()
  expect(heart('p1').getAttribute('aria-pressed')).toBe('true')
  expect(filter().textContent).toBe('1 favorite')
})

test('a 401 visitor_required reopens the dialog and applies the heart after joining', async () => {
  page(true)
  const fetchImpl = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'POST') return res(200, { email: 'ana@example.com', favorites: ['p3'] })
    return fetchImpl.mock.calls.length === 1 ? res(401, { error: 'visitor_required' }) : res(204)
  })
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  heart('p2').click()
  await flush()
  expect(heart('p2').getAttribute('aria-pressed')).toBe('false')
  expect(dialog().hasAttribute('open')).toBe(true)
  submit('ana@example.com')
  await flush()
  expect(heart('p2').getAttribute('aria-pressed')).toBe('true')
  // The server's list is adopted on join.
  expect(heart('p3').getAttribute('aria-pressed')).toBe('true')
  expect(filter().textContent).toBe('2 favorites')
})

test('shows the invalid email message on 400', async () => {
  page(false)
  const fetchImpl = vi.fn(() => res(400, { error: 'invalid_request' }))
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  heart('p1').click()
  const error = dialog().querySelector<HTMLElement>('.join-error')!
  expect(error.hidden).toBe(true)
  submit('nope')
  await flush()
  expect(error.hidden).toBe(false)
  expect(error.textContent).toBe('Enter a valid email address.')
  expect(dialog().hasAttribute('open')).toBe(true)
  expect(heart('p1').getAttribute('aria-pressed')).toBe('false')
})

const COULDNT_SAVE = "Couldn't save. Reload the page and try again."

for (const [name, reply] of [
  ['a server error', () => res(500, { error: 'internal' })],
  ['a network error', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['a 200 without JSON', () => Promise.resolve(new Response('<html>', { status: 200 }))],
] as const) {
  test(`says the save failed on ${name}`, async () => {
    page(false)
    const fetchImpl = vi.fn(reply)
    initFavorites(document, fetchImpl as unknown as typeof fetch)
    heart('p1').click()
    submit('ana@example.com')
    await flush()
    const error = dialog().querySelector<HTMLElement>('.join-error')!
    expect(error.hidden).toBe(false)
    expect(error.textContent).toBe(COULDNT_SAVE)
    expect(dialog().hasAttribute('open')).toBe(true)
    expect(heart('p1').getAttribute('aria-pressed')).toBe('false')
  })
}

test('a 400 after a failure shows the email message again', async () => {
  page(false)
  const fetchImpl = vi.fn().mockReturnValueOnce(res(503)).mockReturnValueOnce(res(400, { error: 'invalid_request' }))
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  heart('p1').click()
  const error = dialog().querySelector<HTMLElement>('.join-error')!
  submit('ana@example.com')
  await flush()
  expect(error.textContent).toBe(COULDNT_SAVE)
  submit('nope')
  await flush()
  expect(error.textContent).toBe('Enter a valid email address.')
})

test('cancel closes the dialog without a request', () => {
  page(false)
  const fetchImpl = vi.fn()
  initFavorites(document, fetchImpl)
  heart('p1').click()
  dialog().querySelector<HTMLButtonElement>('.join-cancel')!.click()
  expect(dialog().hasAttribute('open')).toBe(false)
  expect(fetchImpl).not.toHaveBeenCalled()
})

test('filter shows only favorites and toggles back', () => {
  page(true, ['p1'])
  initFavorites(document, vi.fn())
  const grid = document.getElementById('photos')!
  expect(grid.dataset.filter).toBeUndefined()
  filter().click()
  expect(grid.dataset.filter).toBe('favorites')
  expect(filter().getAttribute('aria-pressed')).toBe('true')
  filter().click()
  expect(grid.dataset.filter).toBeUndefined()
  expect(filter().getAttribute('aria-pressed')).toBe('false')
})

// Two requests in flight could reach the server in either order, leaving it
// with the opposite of what the page shows.
test('quick taps on one heart are sent one at a time, ending on what is shown', async () => {
  page(true)
  const answer: Array<(r: Response) => void> = []
  const fetchImpl = vi.fn((_url: string, _init?: RequestInit) => new Promise<Response>((r) => answer.push(r)))
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  const methods = () => fetchImpl.mock.calls.map(([, init]) => init!.method)
  const ok = () => new Response(null, { status: 204 })

  heart('p1').click()
  heart('p1').click()
  expect(heart('p1').getAttribute('aria-pressed')).toBe('false')
  expect(methods()).toEqual(['PUT'])
  heart('p2').click() // another heart doesn't wait
  expect(methods()).toEqual(['PUT', 'PUT'])
  answer[1](ok())

  answer[0](ok())
  await flush()
  expect(methods()).toEqual(['PUT', 'PUT', 'DELETE'])
  answer[2](ok())
  await flush()
  expect(heart('p1').getAttribute('aria-pressed')).toBe('false')
  expect(heart('p2').getAttribute('aria-pressed')).toBe('true')

  // On, off and on again while the first is out: it already says "on".
  for (let i = 0; i < 3; i++) heart('p3').click()
  answer[3](ok())
  await flush()
  expect(methods()).toHaveLength(4)
  expect(heart('p3').getAttribute('aria-pressed')).toBe('true')
})

test('a failure after quick taps shows what the server last saved', async () => {
  page(true)
  const fetchImpl = vi.fn().mockReturnValueOnce(res(204)).mockReturnValueOnce(res(500))
  initFavorites(document, fetchImpl as unknown as typeof fetch)
  heart('p1').click()
  heart('p1').click()
  await flush()
  expect(fetchImpl).toHaveBeenCalledTimes(2)
  expect(heart('p1').getAttribute('aria-pressed')).toBe('true')
  expect(filter().textContent).toBe('1 favorite')
})
