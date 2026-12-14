import type { Me } from './types'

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

export const api = { me, logout }
