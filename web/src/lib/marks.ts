import { createContext } from 'react'

// hash is FNV-1a, so that a name always gives the same mark.
export function hash(text: string) {
  let h = 0x811c9dc5
  for (let i = 0; i < text.length; i++) {
    h ^= text.charCodeAt(i)
    h = Math.imul(h, 0x01000193)
  }
  return h >>> 0
}

// How many colours a mark can take: --mark-0 to --mark-7.
export const markColors = 8

// Look is how a profile's mark is drawn: its colour, and what its modules
// come from.
export type Look = { color: number; seed: string; photo: string }

// photoURL is where a profile's photo is read from.
export function photoURL(path: string) {
  return '/api/files/' + path.split('/').map(encodeURIComponent).join('/') + '?raw'
}

// looksFor gives each profile its look. Those that chose a colour have it;
// the others get one by their handle's hash, and the next free one when
// another profile already has it, so that two differ by more than shape.
export function looksFor(profiles: { handle: string; color: number | null; mark: string; photo?: string }[]) {
  const out = new Map<string, Look>()
  const taken = new Set<number>()
  for (const p of profiles) if (p.color != null) taken.add(p.color)
  for (const p of [...profiles].sort((a, b) => a.handle.localeCompare(b.handle))) {
    let color = p.color
    if (color == null) {
      color = (hash(p.handle) >>> 13) % markColors
      for (let i = 0; i < markColors && taken.has(color); i++) color = (color + 1) % markColors
      taken.add(color)
    }
    out.set(p.handle, { color, seed: p.mark || p.handle, photo: p.photo ?? '' })
  }
  return out
}

// Looks are the looks of the profiles that are known, by handle.
export const Looks = createContext<Map<string, Look>>(new Map())
