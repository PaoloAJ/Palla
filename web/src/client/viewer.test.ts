import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createViewer } from './viewer'

const ids = ['aaa', 'bbb', 'ccc']
let viewer: ReturnType<typeof createViewer> | undefined
let back: ReturnType<typeof vi.spyOn>

function makeGrid(downloads?: string): HTMLElement {
  document.body.innerHTML =
    `<ul class="grid" id="photos"${downloads === undefined ? '' : ` data-downloads="${downloads}"`}>` +
    ids
      .map(
        (id, i) =>
          `<li><a href="/img/${id}/l" data-photo="${id}" data-index="${i}"><img src="/img/${id}/s" width="3000" height="2000" alt="Photo ${i + 1} of 3"></a></li>`,
      )
      .join('') +
    '<li class="grid-end" aria-hidden="true"></li></ul>'
  return document.getElementById('photos') as HTMLElement
}

const create = (root = document.createElement('html'), downloads?: string) =>
  (viewer = createViewer(makeGrid(downloads), root))
const downloadLink = () => dialog().querySelector<HTMLAnchorElement>('a.viewer-download')
const dialog = () => document.querySelector('.viewer') as HTMLElement
const counter = () => dialog().textContent
const photo = () => dialog().querySelector('img') as HTMLImageElement
const button = (label: string) =>
  [...dialog().querySelectorAll('button')].find((b) => (b.getAttribute('aria-label') ?? b.textContent) === label) as HTMLButtonElement
const tile = (i: number) => document.querySelectorAll<HTMLAnchorElement>('a[data-photo]')[i]
const key = (k: string, shiftKey = false) =>
  document.dispatchEvent(new KeyboardEvent('keydown', { key: k, shiftKey, bubbles: true, cancelable: true }))
const pointer = (type: string, x: number, y: number, isPrimary = true) =>
  dialog().dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y, isPrimary, bubbles: true }))
// Reports whether the viewer claimed the click, then cancels it so jsdom does
// not try to follow the link.
const click = (i: number, init: MouseEventInit = {}) => {
  let claimed = false
  const settle = (e: Event) => {
    claimed = e.defaultPrevented
    e.preventDefault()
  }
  window.addEventListener('click', settle, { once: true })
  tile(i).dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, ...init }))
  return claimed
}
const clickTile = (i: number) => click(i)

beforeEach(() => {
  history.replaceState(null, '', '/g/abc')
  // jsdom traverses history asynchronously; the viewer hides at once and
  // only asks for the navigation, so record the call instead.
  back = vi.spyOn(history, 'back').mockImplementation(() => {})
})

afterEach(() => {
  viewer?.close()
  viewer?.destroy()
  viewer = undefined
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

test('builds one hidden dialog', () => {
  create()
  expect(document.querySelectorAll('.viewer')).toHaveLength(1)
  expect(dialog().hidden).toBe(true)
  expect(dialog().getAttribute('role')).toBe('dialog')
  expect(dialog().getAttribute('aria-modal')).toBe('true')
  expect(dialog().getAttribute('aria-label')).toBe('Photo viewer')
  expect(photo().getAttribute('sizes')).toBe('100vw')
})

test('clicking a tile opens the viewer on that photo', () => {
  create()
  const before = history.length
  expect(clickTile(1)).toBe(true)
  expect(dialog().hidden).toBe(false)
  expect(photo().getAttribute('srcset')).toBe('/img/bbb/m 1600w, /img/bbb/l 2560w')
  expect(photo().alt).toBe('Photo 2 of 3')
  expect(counter()).toContain('2 of 3')
  expect(location.hash).toBe('#p=bbb')
  expect(history.length).toBe(before + 1)
  expect(history.state).toEqual({ viewer: true })
  expect(document.activeElement).toBe(button('Close'))
})

test('arrow keys move without wrapping and replace the history entry', () => {
  create()
  clickTile(1)
  const length = history.length
  key('ArrowRight')
  expect(counter()).toContain('3 of 3')
  expect(location.hash).toBe('#p=ccc')
  expect(history.length).toBe(length)
  expect(button('Next photo').disabled).toBe(true)
  key('ArrowRight')
  expect(counter()).toContain('3 of 3')
  key('ArrowLeft')
  key('ArrowLeft')
  expect(counter()).toContain('1 of 3')
  expect(button('Previous photo').disabled).toBe(true)
  key('ArrowLeft')
  expect(counter()).toContain('1 of 3')
  expect(location.hash).toBe('#p=aaa')
})

test('buttons step through photos and focus leaves a button that becomes disabled', () => {
  create()
  clickTile(1)
  button('Next photo').focus()
  button('Next photo').click()
  expect(counter()).toContain('3 of 3')
  expect(document.activeElement).toBe(button('Close'))
  button('Previous photo').click()
  expect(counter()).toContain('2 of 3')
})

test('Escape closes, returns focus to the current tile and goes back in history', () => {
  create()
  clickTile(1)
  key('ArrowRight')
  key('Escape')
  expect(dialog().hidden).toBe(true)
  expect(document.activeElement).toBe(tile(2))
  expect(back).toHaveBeenCalledTimes(1)
})

test('keys do nothing while closed', () => {
  create()
  const replace = vi.spyOn(history, 'replaceState')
  key('ArrowRight')
  key('Escape')
  expect(dialog().hidden).toBe(true)
  expect(replace).not.toHaveBeenCalled()
  expect(back).not.toHaveBeenCalled()
})

test('Tab cycles within the enabled buttons', () => {
  create()
  clickTile(1)
  key('Tab')
  expect(document.activeElement).toBe(button('Previous photo'))
  key('Tab')
  expect(document.activeElement).toBe(button('Next photo'))
  key('Tab')
  expect(document.activeElement).toBe(button('Close'))
  key('Tab', true)
  expect(document.activeElement).toBe(button('Next photo'))
  key('ArrowRight')
  key('Tab')
  expect(document.activeElement).toBe(button('Previous photo'))
  key('Tab', true)
  expect(document.activeElement).toBe(button('Close'))
})

test('reel view keeps tile taps in the gallery', () => {
  const root = document.createElement('html')
  root.dataset.view = 'reel'
  create(root)
  expect(clickTile(1)).toBe(true)
  expect(dialog().hidden).toBe(true)
  expect(location.hash).toBe('')
})

test('reel view lets modified clicks open the large image', () => {
  const root = document.createElement('html')
  root.dataset.view = 'reel'
  create(root)
  expect(click(1, { ctrlKey: true })).toBe(false)
  expect(dialog().hidden).toBe(true)
})

test('modified clicks open the large image as usual', () => {
  create()
  expect(click(0, { metaKey: true })).toBe(false)
  expect(dialog().hidden).toBe(true)
})

test('a deep link opens its photo without pushing history', () => {
  history.replaceState(null, '', '/g/abc#p=aaa')
  const length = history.length
  create()
  expect(dialog().hidden).toBe(false)
  expect(counter()).toContain('1 of 3')
  expect(history.length).toBe(length)
  key('Escape')
  expect(dialog().hidden).toBe(true)
  expect(back).not.toHaveBeenCalled()
  expect(location.hash).toBe('')
  expect(location.pathname).toBe('/g/abc')
})

test('an unknown deep link is ignored', () => {
  history.replaceState(null, '', '/g/abc#p=nope')
  expect(() => create()).not.toThrow()
  expect(dialog().hidden).toBe(true)
  expect(location.hash).toBe('#p=nope')
})

test('a malformed deep link is ignored', () => {
  history.replaceState(null, '', '/g/abc#p=%E0%A4%A')
  expect(() => create()).not.toThrow()
  expect(dialog().hidden).toBe(true)
})

test('popstate without a photo hash closes without touching history', () => {
  create()
  clickTile(0)
  const replace = vi.spyOn(history, 'replaceState')
  history.pushState(null, '', '/g/abc')
  window.dispatchEvent(new PopStateEvent('popstate', { state: null }))
  expect(dialog().hidden).toBe(true)
  expect(replace).not.toHaveBeenCalled()
  expect(back).not.toHaveBeenCalled()
})

test('swipes move between photos and a downward swipe closes', () => {
  create()
  clickTile(1)
  pointer('pointerdown', 300, 200)
  pointer('pointerup', 200, 210)
  expect(counter()).toContain('3 of 3')
  pointer('pointerdown', 200, 200)
  pointer('pointerup', 300, 190)
  expect(counter()).toContain('2 of 3')
  pointer('pointerdown', 200, 200)
  pointer('pointerup', 230, 240)
  expect(counter()).toContain('2 of 3')
  expect(dialog().hidden).toBe(false)
  pointer('pointerdown', 200, 200)
  pointer('pointerup', 210, 300)
  expect(dialog().hidden).toBe(true)
})

test('a second finger cannot swipe or close', () => {
  create()
  clickTile(1)
  pointer('pointerdown', 300, 200)
  pointer('pointerdown', 400, 200, false)
  pointer('pointerup', 500, 210, false)
  pointer('pointerup', 200, 200)
  expect(counter()).toContain('2 of 3')
  pointer('pointerdown', 300, 200)
  pointer('pointercancel', 300, 200)
  pointer('pointerup', 200, 200)
  expect(counter()).toContain('2 of 3')
  pointer('pointerdown', 200, 200, false)
  pointer('pointerup', 210, 300, false)
  expect(dialog().hidden).toBe(false)
})

test('prefetches the neighbours of the shown photo', () => {
  create()
  const made: HTMLImageElement[] = []
  const Real = window.Image
  vi.spyOn(window, 'Image').mockImplementation(function () {
    const img = new Real()
    made.push(img)
    return img
  })
  viewer!.open(1)
  expect(made).toHaveLength(2)
  expect(made.map((i) => i.getAttribute('srcset'))).toEqual([
    '/img/aaa/m 1600w, /img/aaa/l 2560w',
    '/img/ccc/m 1600w, /img/ccc/l 2560w',
  ])
  expect(made[0].getAttribute('sizes')).toBe('100vw')
  made.length = 0
  viewer!.next()
  expect(made).toHaveLength(1)
})

test('steps only through favorites while the filter is on', () => {
  create()
  const grid = document.getElementById('photos') as HTMLElement
  document.querySelectorAll('li:not(.grid-end)').forEach((li, i) => {
    li.insertAdjacentHTML('beforeend', `<button class="heart" aria-pressed="${i !== 1}"></button>`)
  })
  grid.dataset.filter = 'favorites'
  expect(clickTile(0)).toBe(true)
  expect(photo().alt).toBe('Photo 1 of 3')
  button('Next photo').click()
  expect(photo().alt).toBe('Photo 3 of 3')
  expect(button('Next photo').disabled).toBe(true)
  key('ArrowLeft')
  expect(photo().alt).toBe('Photo 1 of 3')
  // Un-hearting the open photo leaves it open but not steppable-to.
  document.querySelectorAll('.heart')[0].setAttribute('aria-pressed', 'false')
  key('ArrowRight')
  expect(photo().alt).toBe('Photo 3 of 3')
  key('ArrowLeft')
  expect(photo().alt).toBe('Photo 3 of 3')
  delete grid.dataset.filter
  key('ArrowLeft')
  expect(photo().alt).toBe('Photo 2 of 3')
})

test('viewer counts only favorites while filtering', () => {
  create()
  const grid = document.getElementById('photos') as HTMLElement
  document.querySelectorAll('li:not(.grid-end)').forEach((li, i) => {
    li.insertAdjacentHTML('beforeend', `<button class="heart" aria-pressed="${i !== 1}"></button>`)
  })
  clickTile(0)
  expect(counter()).toContain('1 of 3')
  grid.dataset.filter = 'favorites'
  button('Close').click()
  clickTile(0)
  expect(counter()).toContain('1 of 2')
  button('Next photo').click()
  expect(counter()).toContain('2 of 2')
  key('ArrowLeft')
  expect(counter()).toContain('1 of 2')
})

test('an open photo that is not a favorite counts among all photos while filtering', () => {
  create()
  const grid = document.getElementById('photos') as HTMLElement
  document.querySelectorAll('li:not(.grid-end)').forEach((li, i) => {
    li.insertAdjacentHTML('beforeend', `<button class="heart" aria-pressed="${i !== 0}"></button>`)
  })
  grid.dataset.filter = 'favorites'
  clickTile(0)
  expect(counter()).toContain('1 of 3')
  button('Next photo').click()
  expect(counter()).toContain('1 of 2')
})

test('the counter follows favorites that change while the viewer is open', async () => {
  create()
  const grid = document.getElementById('photos') as HTMLElement
  document.querySelectorAll('li:not(.grid-end)').forEach((li) => {
    li.insertAdjacentHTML('beforeend', `<button class="heart" aria-pressed="true"></button>`)
  })
  grid.dataset.filter = 'favorites'
  clickTile(1)
  expect(counter()).toContain('2 of 3')
  // As when the server refuses a heart and the page puts it back.
  document.querySelectorAll('.heart')[2].setAttribute('aria-pressed', 'false')
  await Promise.resolve()
  expect(counter()).toContain('2 of 2')
  expect(button('Next photo').disabled).toBe(true)
})

test('the Download link follows the open photo when downloads are on', () => {
  create(undefined, 'true')
  clickTile(1)
  const link = downloadLink()
  expect(link?.textContent).toBe('Download')
  expect(link?.getAttribute('href')).toBe('/dl/photo/bbb')
  key('ArrowRight')
  expect(link?.getAttribute('href')).toBe('/dl/photo/ccc')
  button('Previous photo').click()
  button('Previous photo').click()
  expect(link?.getAttribute('href')).toBe('/dl/photo/aaa')
})

test('Tab reaches the Download link', () => {
  create(undefined, 'true')
  clickTile(1)
  key('Tab')
  key('Tab')
  expect(document.activeElement).toBe(button('Next photo'))
  key('Tab')
  expect(document.activeElement).toBe(downloadLink())
  key('Tab')
  expect(document.activeElement).toBe(button('Close'))
  key('Tab', true)
  expect(document.activeElement).toBe(downloadLink())
})

test('no Download link unless the grid allows downloads', () => {
  for (const value of [undefined, 'false', '']) {
    create(undefined, value)
    clickTile(0)
    expect(downloadLink()).toBeNull()
    expect(dialog().textContent).not.toContain('Download')
    viewer?.close()
    viewer?.destroy()
    viewer = undefined
    document.body.innerHTML = ''
  }
})

test('a pinch-zoomed page does not swipe or close', () => {
  Object.defineProperty(window, 'visualViewport', { value: { scale: 2 }, configurable: true })
  try {
    create()
    clickTile(1)
    pointer('pointerdown', 300, 200)
    pointer('pointerup', 200, 210)
    expect(counter()).toContain('2 of 3')
    pointer('pointerdown', 200, 100)
    pointer('pointerup', 200, 300)
    expect(dialog().hidden).toBe(false)
  } finally {
    delete (window as { visualViewport?: unknown }).visualViewport
  }
})

test('closing clears the photo so reopening never shows the previous one', () => {
  create()
  clickTile(0)
  key('Escape')
  expect(photo().hasAttribute('srcset')).toBe(false)
  expect(photo().alt).toBe('')
  clickTile(2)
  expect(photo().getAttribute('srcset')).toBe('/img/ccc/m 1600w, /img/ccc/l 2560w')
})

// jsdom loads no images, so a tile counts as loaded only when told to.
const loadTile = (i: number, src: string) => {
  const img = tile(i).querySelector('img') as HTMLImageElement
  Object.defineProperty(img, 'complete', { value: true })
  Object.defineProperty(img, 'currentSrc', { value: src })
}

test('shows the grid photo until the large copy has loaded', () => {
  create()
  loadTile(1, 'http://localhost/img/bbb/t')
  clickTile(1)
  expect(photo().style.backgroundImage).toContain('/img/bbb/t')
  photo().dispatchEvent(new Event('load'))
  expect(photo().style.backgroundImage).toBe('')
})

test('uses the small copy while loading when the tile itself has not loaded', () => {
  create()
  clickTile(1)
  viewer!.next()
  expect(photo().style.backgroundImage).toContain('/img/ccc/s')
})

// An <img> keeps showing its old photo until the new one arrives, which would
// hide the preview.
test('each photo gets a fresh image, and a late load of the last one changes nothing', () => {
  create()
  clickTile(0)
  const first = photo()
  viewer!.next()
  expect(photo()).not.toBe(first)
  expect(dialog().querySelectorAll('img')).toHaveLength(1)
  expect(photo().classList.contains('viewer-change')).toBe(true)
  first.dispatchEvent(new Event('load'))
  expect(photo().style.backgroundImage).toContain('/img/bbb/s')
})

test('portraits and small photos are offered at their real widths', () => {
  const grid = makeGrid()
  const size = (i: number, w: number, h: number) => {
    const img = grid.querySelectorAll('img')[i]
    img.setAttribute('width', String(w))
    img.setAttribute('height', String(h))
  }
  size(0, 4000, 6000)
  size(1, 1122, 1402)
  viewer = createViewer(grid, document.createElement('html'))
  clickTile(0)
  expect(photo().getAttribute('srcset')).toBe('/img/aaa/m 1067w, /img/aaa/l 1707w')
  viewer.next()
  expect(photo().getAttribute('srcset')).toBe('/img/bbb/l 1122w')
})

test('arrow keys held with Cmd, Ctrl or Alt are left to the browser', () => {
  create()
  clickTile(1)
  for (const mod of ['metaKey', 'ctrlKey', 'altKey']) {
    const e = new KeyboardEvent('keydown', { key: 'ArrowRight', [mod]: true, bubbles: true, cancelable: true })
    document.dispatchEvent(e)
    expect(counter()).toContain('2 of 3')
  }
  key('ArrowRight')
  expect(counter()).toContain('3 of 3')
})

test('Forward onto a photo link reopens the viewer on that photo', () => {
  create()
  clickTile(0)
  key('Escape')
  expect(dialog().hidden).toBe(true)
  history.replaceState({ viewer: true }, '', '/g/abc#p=ccc')
  window.dispatchEvent(new PopStateEvent('popstate', { state: { viewer: true } }))
  expect(dialog().hidden).toBe(false)
  expect(photo().alt).toBe('Photo 3 of 3')
  // The entry came from the viewer, so closing goes back over it again.
  back.mockClear()
  key('Escape')
  expect(back).toHaveBeenCalledTimes(1)
})

test('popstate onto an unknown photo link closes the viewer', () => {
  create()
  clickTile(0)
  history.replaceState(null, '', '/g/abc#p=zzz')
  window.dispatchEvent(new PopStateEvent('popstate', { state: null }))
  expect(dialog().hidden).toBe(true)
})

test('destroy removes the dialog and stops listening', () => {
  const v = create()
  clickTile(0)
  v.destroy()
  viewer = undefined
  expect(document.querySelector('.viewer')).toBeNull()
  expect(clickTile(1)).toBe(false)
  history.replaceState({ viewer: true }, '', '/g/abc#p=bbb')
  window.dispatchEvent(new PopStateEvent('popstate', { state: { viewer: true } }))
  expect(document.querySelector('.viewer')).toBeNull()
})

function addHearts(pressed: boolean[]) {
  const pressTile = vi.fn()
  document.querySelectorAll('li:not(.grid-end)').forEach((li, i) => {
    li.insertAdjacentHTML('beforeend', `<button class="heart" aria-pressed="${pressed[i]}"></button>`)
    const heart = li.querySelector('.heart') as HTMLButtonElement
    heart.addEventListener('click', () => {
      pressTile(i)
      heart.setAttribute('aria-pressed', String(heart.getAttribute('aria-pressed') !== 'true'))
    })
  })
  return pressTile
}

test('the heart presses the open photo’s own heart and shows its state', async () => {
  const grid = makeGrid()
  const pressTile = addHearts([false, true, false])
  viewer = createViewer(grid, document.createElement('html'))
  clickTile(1)
  const heart = button('Favorite')
  expect(heart.textContent).toBe('Favorited')
  expect(heart.getAttribute('aria-pressed')).toBe('true')
  key('ArrowRight')
  expect(heart.textContent).toBe('Favorite')
  heart.click()
  await Promise.resolve()
  expect(pressTile.mock.calls).toEqual([[2]])
  expect(heart.textContent).toBe('Favorited')
  expect(heart.getAttribute('aria-pressed')).toBe('true')
})

test('Tab reaches the heart after Next', () => {
  const grid = makeGrid()
  addHearts([false, false, false])
  viewer = createViewer(grid, document.createElement('html'))
  clickTile(1)
  button('Next photo').focus()
  key('Tab')
  expect(document.activeElement).toBe(button('Favorite'))
  key('Tab')
  expect(document.activeElement).toBe(button('Close'))
})

test('no heart when the page has none', () => {
  create()
  clickTile(1)
  expect(button('Favorite')).toBeUndefined()
})

test('leaves the keyboard to the email dialog while it is open', () => {
  create()
  clickTile(1)
  document.body.insertAdjacentHTML('beforeend', '<dialog open></dialog>')
  key('Escape')
  key('ArrowRight')
  expect(dialog().hidden).toBe(false)
  expect(counter()).toContain('2 of 3')
})
