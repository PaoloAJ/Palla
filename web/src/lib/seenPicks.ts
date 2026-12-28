// Which picks this browser has already shown the photographer, so the gallery
// list can point out newer ones.
const key = (galleryId: string) => `palla.picks.${galleryId}`

export function markPicksSeen(galleryId: string, lastPickAt: string | null | undefined): void {
  if (!lastPickAt) return
  try {
    localStorage.setItem(key(galleryId), lastPickAt)
  } catch {
    // storage refused: the picks stay marked as new
  }
}

export function hasNewPicks(galleryId: string, lastPickAt: string | null): boolean {
  if (!lastPickAt) return false
  try {
    const seen = localStorage.getItem(key(galleryId))
    return seen === null || Date.parse(lastPickAt) > Date.parse(seen)
  } catch {
    return false
  }
}
