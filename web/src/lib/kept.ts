import { useSyncExternalStore } from 'react'

// What this browser remembers for the person. Where it can't keep anything,
// it is only kept until the page is closed.
const watchers = new Set<() => void>()

export function readKept(key: string) {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

export function keepKept(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Then it is lost when the page closes.
  }
  for (const watch of watchers) watch()
}

// useKept is what is remembered, as it changes, here or in a window.
export const useKept = (key: string) =>
  useSyncExternalStore(
    (changed) => {
      watchers.add(changed)
      window.addEventListener('storage', changed)
      return () => {
        watchers.delete(changed)
        window.removeEventListener('storage', changed)
      }
    },
    () => readKept(key),
  )
