import { photoSrcset } from '../shared/photoSizes'

// Full-screen viewer for the client gallery grid. Without JavaScript, tile
// links open the large image directly; in reel view a tap does nothing.

// Photo ids are written into the hash as they are, so they are compared raw;
// decoding would throw on a malformed link.
const hashId = (): string | null => (location.hash.startsWith('#p=') ? location.hash.slice(3) : null)

function button(className: string, onClick: () => void): HTMLButtonElement {
  const b = document.createElement('button')
  b.type = 'button'
  b.className = className
  b.addEventListener('click', onClick)
  return b
}

export function createViewer(grid: HTMLElement, root: HTMLElement = document.documentElement) {
  const links = [...grid.querySelectorAll<HTMLAnchorElement>('a[data-photo]')]
  const id = (i: number) => links[i].dataset.photo as string
  const tileImg = (i: number) => links[i].querySelector('img') as HTMLImageElement
  const srcset = (i: number) => {
    const t = tileImg(i)
    return photoSrcset(id(i), Number(t.getAttribute('width')), Number(t.getAttribute('height')), ['m', 'l'])
  }
  let current = -1
  let pushed = false
  let start: { x: number; y: number } | null = null

  const el = document.createElement('div')
  el.className = 'viewer'
  el.setAttribute('role', 'dialog')
  el.setAttribute('aria-modal', 'true')
  el.setAttribute('aria-label', 'Photo viewer')
  el.hidden = true
  let img = document.createElement('img')
  img.sizes = '100vw'
  const count = document.createElement('span')
  count.className = 'viewer-count'
  const prevButton = button('viewer-step viewer-prev', prev)
  prevButton.setAttribute('aria-label', 'Previous photo')
  const nextButton = button('viewer-step viewer-next', next)
  nextButton.setAttribute('aria-label', 'Next photo')
  const closeButton = button('', close)
  closeButton.textContent = 'Close'
  // Presses the tile's own heart, so favorites.ts saves it, asks for an email
  // when it has to and puts it back if the server refuses.
  const tileHeart = (i: number) => links[i].closest('li')?.querySelector<HTMLButtonElement>('.heart') ?? null
  const isFavorite = (i: number) => tileHeart(i)?.getAttribute('aria-pressed') === 'true'
  const heartButton = grid.querySelector('.heart') ? button('viewer-heart', () => tileHeart(current)?.click()) : null
  heartButton?.setAttribute('aria-label', 'Favorite')
  // The server marks the grid when the visitor may download originals.
  let download: HTMLAnchorElement | null = null
  if (grid.dataset.downloads === 'true') {
    download = document.createElement('a')
    download.className = 'viewer-download'
    download.textContent = 'Download'
  }
  const bar = document.createElement('div')
  bar.className = 'viewer-bar'
  const actions = document.createElement('div')
  actions.className = 'viewer-actions'
  actions.append(...(download ? [download] : []), closeButton)
  bar.append(count, actions)
  el.append(prevButton, img, nextButton, ...(heartButton ? [heartButton] : []), bar)
  document.body.append(el)

  // With the favorites filter on, hidden tiles are skipped. The open photo may
  // itself have been un-hearted; it stays, only stepping avoids hidden tiles.
  const filtered = () => grid.dataset.filter === 'favorites'
  const visible = (i: number) => !filtered() || isFavorite(i)
  function neighbor(i: number, by: number): number {
    for (let n = i + by; n >= 0 && n < links.length; n += by) if (visible(n)) return n
    return -1
  }

  // While filtering, the counter counts favorites only. A photo that isn't one
  // (just un-hearted, or opened from a link) has no place among them, so it
  // counts among all photos.
  function position(i: number): string {
    if (!filtered() || !visible(i)) return `${i + 1} of ${links.length}`
    let at = 0
    let total = 0
    for (let n = 0; n < links.length; n++) {
      if (!visible(n)) continue
      total++
      if (n <= i) at++
    }
    return `${at} of ${total}`
  }

  function refreshBar() {
    count.textContent = position(current)
    prevButton.disabled = neighbor(current, -1) === -1
    nextButton.disabled = neighbor(current, 1) === -1
    if (heartButton) {
      const on = isFavorite(current)
      heartButton.setAttribute('aria-pressed', String(on))
      heartButton.textContent = on ? 'Favorited' : 'Favorite'
    }
    if (document.activeElement instanceof HTMLButtonElement && document.activeElement.disabled) closeButton.focus()
  }

  // Hearts change under an open viewer: one pressed here, or a refused one put
  // back when the server answers.
  const hearts = new MutationObserver(() => {
    if (!el.hidden) refreshBar()
  })
  hearts.observe(grid, { subtree: true, attributeFilter: ['aria-pressed'] })

  function show(i: number) {
    const changed = current !== -1 && !el.hidden
    current = i
    // A fresh element, because an <img> keeps showing its old photo until the
    // new one arrives. Until then the grid's copy shows through from behind.
    const fresh = document.createElement('img')
    const tile = tileImg(i)
    const preview = tile.complete && tile.currentSrc ? tile.currentSrc : `/img/${id(i)}/s`
    fresh.style.backgroundImage = `url("${preview}")`
    fresh.addEventListener('load', () => (fresh.style.backgroundImage = ''))
    fresh.sizes = '100vw'
    fresh.srcset = srcset(i)
    fresh.alt = tile.alt
    // Plays the photo-change fade.
    if (changed) fresh.className = 'viewer-change'
    img.replaceWith(fresh)
    img = fresh
    download?.setAttribute('href', '/dl/photo/' + id(i))
    for (const n of [neighbor(i, -1), neighbor(i, 1)]) {
      if (n === -1) continue
      const pre = new Image()
      pre.sizes = '100vw'
      pre.srcset = srcset(n)
    }
    refreshBar()
  }

  function reveal(i: number) {
    show(i)
    if (!el.hidden) return
    el.hidden = false
    document.addEventListener('keydown', onKey)
    closeButton.focus()
  }

  // Records the shown photo in the URL. Only opening adds a history entry;
  // stepping replaces it, so Back always closes the viewer.
  function setHash(i: number, push = false) {
    if (push) history.pushState({ viewer: true }, '', '#p=' + id(i))
    else history.replaceState({ viewer: true }, '', '#p=' + id(i))
  }

  function open(i: number) {
    if (i < 0 || i >= links.length) return
    const wasOpen = !el.hidden
    reveal(i)
    setHash(i, !wasOpen)
    if (!wasOpen) pushed = true
  }

  function step(by: number) {
    if (el.hidden) return
    const i = neighbor(current, by)
    if (i === -1) return
    show(i)
    setHash(i)
  }

  function next() {
    step(1)
  }

  function prev() {
    step(-1)
  }

  // Hides the dialog; the caller decides what happens to history.
  function hide() {
    if (el.hidden) return false
    el.hidden = true
    document.removeEventListener('keydown', onKey)
    // Drop the photo, so the next open starts blank instead of showing this
    // one until the new image loads.
    img.removeAttribute('srcset')
    img.style.backgroundImage = ''
    img.alt = ''
    img.classList.remove('viewer-change')
    links[current].focus()
    return true
  }

  function close() {
    if (!hide()) return
    if (pushed && history.state?.viewer) history.back()
    else history.replaceState(null, '', location.pathname + location.search)
    pushed = false
  }

  function onKey(e: KeyboardEvent) {
    // The email dialog is on top and has the keyboard.
    if (document.querySelector('dialog[open]')) return
    // Cmd, Ctrl or Alt with an arrow is a browser or system shortcut.
    if (e.metaKey || e.ctrlKey || e.altKey) {
      if (e.key !== 'Escape' && e.key !== 'Tab') return
    }
    if (e.key === 'ArrowLeft') prev()
    else if (e.key === 'ArrowRight') next()
    else if (e.key === 'Escape') close()
    else if (e.key === 'Tab') {
      e.preventDefault()
      const stops = ([prevButton, nextButton, heartButton, download, closeButton] as (HTMLElement | null)[]).filter(
        (b): b is HTMLElement => b !== null && !(b instanceof HTMLButtonElement && b.disabled),
      )
      const at = stops.indexOf(document.activeElement as HTMLElement)
      const to = at === -1 ? 0 : (at + (e.shiftKey ? -1 : 1) + stops.length) % stops.length
      stops[to].focus()
    }
  }

  function onGridClick(e: MouseEvent) {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    const link = (e.target as Element).closest<HTMLAnchorElement>('a[data-photo]')
    const i = link ? links.indexOf(link) : -1
    if (i === -1) return
    e.preventDefault()
    if (root.dataset.view !== 'reel') open(i)
  }
  grid.addEventListener('click', onGridClick)

  // Only a lone first finger swipes: a second finger (a pinch) or a
  // cancelled pointer ends the gesture, so pinching can't step or close.
  el.addEventListener('pointerdown', (e) => {
    start = e.isPrimary ? { x: e.clientX, y: e.clientY } : null
  })
  el.addEventListener('pointercancel', () => {
    start = null
  })
  el.addEventListener('pointerup', (e) => {
    if (!start || !e.isPrimary) return
    const dx = e.clientX - start.x
    const dy = e.clientY - start.y
    start = null
    // Zoomed in, a one-finger drag pans the photo.
    if ((window.visualViewport?.scale ?? 1) > 1) return
    // A swipe must travel 50px and be more sideways than up or down, so a
    // drifting downward swipe still closes and a wobbly sideways one steps.
    if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy)) step(dx < 0 ? 1 : -1)
    else if (dy > 80) close()
  })

  // Back closes the viewer; Forward onto a photo link reopens it there. An
  // entry whose state the viewer wrote sits on top of the gallery's own, so
  // closing from it goes back again.
  function onPop() {
    const h = hashId()
    const i = h === null ? -1 : links.findIndex((a) => a.dataset.photo === h)
    if (i === -1) {
      hide()
      pushed = false
      return
    }
    reveal(i)
    pushed = history.state?.viewer === true
  }
  window.addEventListener('popstate', onPop)

  // Removes the dialog and every listener outside it; history is left as is.
  function destroy() {
    hearts.disconnect()
    document.removeEventListener('keydown', onKey)
    grid.removeEventListener('click', onGridClick)
    window.removeEventListener('popstate', onPop)
    el.remove()
  }

  const deep = hashId()
  const at = deep === null ? -1 : links.findIndex((a) => a.dataset.photo === deep)
  if (at !== -1) {
    reveal(at)
    history.replaceState({ viewer: true }, '', location.href)
  }

  return { open, close, next, prev, destroy }
}
