import { copyText } from '../lib/clipboard'
import { copyNames } from '../lib/filenames'

// The landing page's sample gallery. The server renders all of it, with a few
// photos already picked; the hearts here change what's picked and the list of
// filenames below follows. Nothing is saved.
export function mountSample(doc: Document = document): void {
  const hearts = [...doc.querySelectorAll<HTMLButtonElement>('.sample button[data-name]')]
  const names = [...doc.querySelectorAll<HTMLElement>('#picked li')]
  const get = (id: string) => doc.getElementById(id)
  const favorites = get('favorites')
  const count = get('picked-count')
  const none = get('picked-none')
  const copy = get('copy')
  const status = get('copy-status')
  if (!favorites || !count || !none || !copy || !status) return

  const picked = () => hearts.filter((h) => h.getAttribute('aria-pressed') === 'true').map((h) => h.dataset.name!)

  function show() {
    const now = picked()
    for (const li of names) li.hidden = !now.includes(li.textContent!)
    favorites!.textContent = `Favorites (${now.length})`
    count!.textContent = now.length === 1 ? '1 photo' : `${now.length} photos`
    none!.hidden = now.length > 0
    copy!.hidden = now.length === 0
    status!.textContent = ''
  }

  for (const h of hearts) {
    h.addEventListener('click', () => {
      h.setAttribute('aria-pressed', String(h.getAttribute('aria-pressed') !== 'true'))
      show()
    })
  }
  copy.addEventListener('click', () => {
    copyText(copyNames(picked())).then(
      () => (status.textContent = 'Copied.'),
      () => (status.textContent = "Couldn't copy. Select the filenames and copy them by hand."),
    )
  })
}
