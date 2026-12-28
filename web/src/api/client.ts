import type { Gallery, GalleryFavorites, Me, Photo, SizeName } from './types'

export class ApiError extends Error {
  status: number
  code: string
  constructor(status: number, code: string) {
    super(`request failed: ${status} ${code}`)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function fail(res: Response): Promise<never> {
  let code = 'unknown'
  try {
    const body = (await res.json()) as { error?: unknown }
    if (typeof body.error === 'string') code = body.error
  } catch {
    // no JSON body
  }
  throw new ApiError(res.status, code)
}

async function request(url: string, init: RequestInit = {}): Promise<Response> {
  const res = await fetch(url, { credentials: 'same-origin', ...init })
  if (!res.ok) await fail(res)
  return res
}

function sendJSON(method: string, body: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }
}

async function me(): Promise<Me | null> {
  const res = await fetch('/api/me', { credentials: 'same-origin' })
  if (res.status === 401) return null
  if (!res.ok) throw new Error(`GET /api/me failed: ${res.status}`)
  return (await res.json()) as Me
}

async function logout(): Promise<void> {
  const res = await fetch('/auth/logout', { method: 'POST', credentials: 'same-origin' })
  if (!res.ok) throw new Error(`POST /auth/logout failed: ${res.status}`)
}

async function listGalleries(): Promise<Gallery[]> {
  const res = await request('/api/galleries')
  return ((await res.json()) as { galleries: Gallery[] }).galleries
}

async function createGallery(title: string): Promise<Gallery> {
  const res = await request('/api/galleries', sendJSON('POST', { title }))
  return (await res.json()) as Gallery
}

async function getGallery(id: string): Promise<{ gallery: Gallery; photos: Photo[] }> {
  const res = await request(`/api/galleries/${id}`)
  return (await res.json()) as { gallery: Gallery; photos: Photo[] }
}

export type RegisterPhotoBody = {
  filename: string
  mime: string
  bytes: number
  width: number
  height: number
  takenAt?: string
  // Size of all the web copies together.
  copyBytes: number
}

async function registerPhoto(galleryId: string, body: RegisterPhotoBody): Promise<{ photoId: string; uploadUrl: string }> {
  const res = await request(`/api/galleries/${galleryId}/photos`, sendJSON('POST', body))
  return (await res.json()) as { photoId: string; uploadUrl: string }
}

async function putSize(photoId: string, size: SizeName, blob: Blob): Promise<void> {
  await request(`/api/photos/${photoId}/sizes/${size}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'image/jpeg' },
    body: blob,
  })
}

async function completePhoto(photoId: string, driveFileId: string): Promise<Photo> {
  const res = await request(`/api/photos/${photoId}/complete`, sendJSON('POST', { driveFileId }))
  return (await res.json()) as Photo
}

export type SettingsPatch = {
  password?: string | null
  downloads?: boolean
  expiresAt?: string | null
  coverPhotoId?: string | null
}

async function updateSettings(id: string, patch: SettingsPatch): Promise<Gallery> {
  const res = await request(`/api/galleries/${id}`, sendJSON('PATCH', patch))
  return (await res.json()) as Gallery
}

async function newLink(id: string): Promise<Gallery> {
  const res = await request(`/api/galleries/${id}/link`, { method: 'POST' })
  return (await res.json()) as Gallery
}

async function galleryFavorites(id: string): Promise<GalleryFavorites> {
  const res = await request(`/api/galleries/${id}/favorites`)
  return (await res.json()) as GalleryFavorites
}

async function markPicksSeen(id: string, lastPickAt: string): Promise<void> {
  await request(`/api/galleries/${id}/favorites/seen`, sendJSON('POST', { lastPickAt }))
}

async function deleteGallery(id: string): Promise<void> {
  await request(`/api/galleries/${id}`, { method: 'DELETE' })
}

async function recheckPhoto(id: string): Promise<Photo> {
  const res = await request(`/api/photos/${id}/recheck`, { method: 'POST' })
  return (await res.json()) as Photo
}

async function deletePhoto(id: string): Promise<void> {
  await request(`/api/photos/${id}`, { method: 'DELETE' })
}

async function deleteAccount(confirmEmail: string): Promise<void> {
  await request('/api/me', sendJSON('DELETE', { confirm: confirmEmail }))
}

export const api = {
  me,
  logout,
  listGalleries,
  createGallery,
  getGallery,
  registerPhoto,
  putSize,
  completePhoto,
  updateSettings,
  newLink,
  galleryFavorites,
  markPicksSeen,
  deleteGallery,
  deletePhoto,
  recheckPhoto,
  deleteAccount,
}

export function errorCode(err: unknown): string {
  return err instanceof ApiError ? err.code : 'unknown'
}

// Failures where retrying (or pressing Retry) cannot help; the user must act instead.
const TERMINAL_CODES = [
  'storage_full', 'storage_limit', 'server_full', 'reconnect_required', 'unsupported_type', 'too_large', 'unauthenticated',
]
export function isTerminal(code: string): boolean {
  return TERMINAL_CODES.includes(code)
}
