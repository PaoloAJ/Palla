// Mirrors the JSON returned by the Go server (internal/httpapi).
export type Me = { id: string; email: string; name: string }

export type Gallery = {
  id: string; slug: string; title: string; createdAt: string; photoCount: number
  coverPhotoId: string | null
}
export type Photo = {
  id: string
  filename: string
  width: number
  height: number
  takenAt: string | null
  position: number
}
export type SizeName = 's' | 'm' | 'l'
