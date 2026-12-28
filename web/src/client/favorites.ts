// Hearts, the favorites filter and the email dialog. The server renders all of
// them hidden; this script reveals them, so without JavaScript there are none.

const JSON_HEADERS = { 'Content-Type': 'application/json' }

export function initFavorites(root: Document, fetchImpl: typeof fetch = (...a) => fetch(...a)): void {
  const main = root.querySelector<HTMLElement>('main[data-slug]')
  const grid = root.getElementById('photos')
  const dialog = root.querySelector<HTMLDialogElement>('dialog.join')
  if (!main || !grid || !dialog) return
  const base = `/g/${main.dataset.slug}`
  const filter = root.querySelector<HTMLButtonElement>('.fav-filter')
  const form = dialog.querySelector('form') as HTMLFormElement
  const input = dialog.querySelector('input') as HTMLInputElement
  const error = dialog.querySelector('.join-error') as HTMLElement
  const hearts = [...grid.querySelectorAll<HTMLButtonElement>('button.heart')]
  let visitor = main.dataset.visitor === 'true'
  let pending: HTMLButtonElement | null = null

  const pressed = (h: HTMLElement) => h.getAttribute('aria-pressed') === 'true'
  const setPressed = (h: HTMLElement, on: boolean) => h.setAttribute('aria-pressed', String(on))
  function refreshCount() {
    if (!filter) return
    const n = hearts.filter(pressed).length
    const [count, word] = filter.children
    count.textContent = String(n)
    word.textContent = n === 1 ? ' favorite' : ' favorites'
  }

  function openDialog() {
    error.hidden = true
    if (typeof dialog!.showModal === 'function') dialog!.showModal()
    else dialog!.setAttribute('open', '')
    input.focus()
  }
  function closeDialog() {
    if (typeof dialog!.close === 'function') dialog!.close()
    else dialog!.removeAttribute('open')
  }

  // What the server has for each heart, and the hearts with a request out.
  const saved = new Map(hearts.map((h) => [h, pressed(h)]))
  const sending = new Set<HTMLButtonElement>()

  // Optimistic: flip now, put it back if the server says no. A heart has one
  // request out at a time, so quick taps can't arrive in the wrong order; the
  // next one goes out only if the heart still differs from what was saved.
  async function toggle(h: HTMLButtonElement) {
    setPressed(h, !pressed(h))
    refreshCount()
    if (sending.has(h)) return
    sending.add(h)
    while (pressed(h) !== saved.get(h)) {
      const on = pressed(h)
      const status = await send(h, on)
      if (status === 204) {
        saved.set(h, on)
        continue
      }
      setPressed(h, saved.get(h) === true)
      refreshCount()
      if (status === 401) {
        visitor = false
        pending = h
        openDialog()
      }
    }
    sending.delete(h)
  }

  // The response's status, or 0 when there was none (offline).
  async function send(h: HTMLButtonElement, on: boolean): Promise<number> {
    try {
      const r = await fetchImpl(`${base}/favorites/${h.dataset.photo}`, {
        method: on ? 'PUT' : 'DELETE',
        credentials: 'same-origin',
      })
      return r.status
    } catch {
      return 0
    }
  }

  // The page renders the invalid-email copy; anything else that goes wrong
  // isn't the visitor's typing.
  const invalidEmail = error.textContent
  function showError(text: string | null) {
    error.textContent = text
    error.hidden = false
  }

  async function join(email: string) {
    let body: { favorites?: string[] } | null
    try {
      const r = await fetchImpl(`${base}/visitor`, {
        method: 'POST',
        headers: JSON_HEADERS,
        credentials: 'same-origin',
        body: JSON.stringify({ email }),
      })
      if (r.status === 400) return showError(invalidEmail)
      if (!r.ok) throw r
      body = await r.json()
    } catch {
      return showError("Couldn't save. Reload the page and try again.")
    }
    const mine = new Set(body?.favorites ?? [])
    visitor = true
    for (const h of hearts) {
      const on = mine.has(h.dataset.photo as string)
      saved.set(h, on)
      setPressed(h, on)
    }
    refreshCount()
    const h = pending
    pending = null
    closeDialog()
    if (h && !pressed(h)) void toggle(h)
  }

  grid.addEventListener('click', (e) => {
    const h = (e.target as Element).closest<HTMLButtonElement>('button.heart')
    if (!h) return
    if (visitor) void toggle(h)
    else {
      pending = h
      openDialog()
    }
  })

  form.addEventListener('submit', (e) => {
    e.preventDefault()
    void join(input.value)
  })
  dialog.querySelector('.join-cancel')?.addEventListener('click', () => {
    pending = null
    closeDialog()
  })
  dialog.addEventListener('close', () => {
    pending = null
  })

  filter?.addEventListener('click', () => {
    const on = !pressed(filter)
    setPressed(filter, on)
    if (on) grid.dataset.filter = 'favorites'
    else delete grid.dataset.filter
  })

  for (const h of hearts) h.hidden = false
  if (filter) filter.hidden = false
  refreshCount()
}
