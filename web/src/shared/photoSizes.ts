import type { SizeName } from '../api/types'

// Long edges of the web copies. internal/media/render.go has the same.
export const SIZES: Record<SizeName, number> = { s: 400, t: 800, m: 1600, l: 2560 }

export function fitWithin(w: number, h: number, longEdge: number): { width: number; height: number } {
  const scale = Math.min(1, longEdge / Math.max(w, h))
  // A zero edge can't be drawn or encoded; keep at least 1px.
  return { width: Math.max(1, Math.round(w * scale)), height: Math.max(1, Math.round(h * scale)) }
}

// The srcset offering these copies, smallest first, of a w x h photo. Copies
// of a small photo can come out the same width; only the largest is kept.
export function photoSrcset(id: string, w: number, h: number, sizes: SizeName[]): string {
  const widths = sizes.map((s) => fitWithin(w, h, SIZES[s]).width)
  return sizes
    .map((s, i) => `/img/${id}/${s} ${widths[i]}w`)
    .filter((_, i) => widths[i] !== widths[i + 1])
    .join(', ')
}
