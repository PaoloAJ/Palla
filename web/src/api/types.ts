// Mirrors the JSON returned by the Go server (internal/httpapi).
export type Me = {
  id: string; email: string; name: string
  // Bytes on Palla's server; a limit of 0 means there is none.
  storage?: Storage
}

export type Storage = {
  used: number; limit: number
  // The ones that take any, largest first.
  galleries: { id: string; title: string; used: number }[]
}

export type Gallery = {
  id: string; slug: string; title: string; createdAt: string; photoCount: number
  coverPhotoId: string | null
  hasPassword: boolean
  downloads: boolean
  expiresAt: string | null
  // How many people have favorites here, and when the latest was picked.
  pickerCount: number
  lastPickAt: string | null
  // Whether any were made since the photographer last opened Favorites.
  newPicks: boolean
}
export type Photo = {
  id: string
  filename: string
  width: number
  height: number
  takenAt: string | null
  position: number
  status: 'ready' | 'missing'
}
export type SizeName = 's' | 't' | 'm' | 'l'

export type GalleryFavorites = { visitors: VisitorPicks[]; lastPickAt: string | null }
export type VisitorPicks = { email: string; since: string; photos: { id: string; filename: string }[] }
