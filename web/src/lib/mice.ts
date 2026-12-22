import type { CanvasPeer } from '@/lib/api'

type At = CanvasPeer['cursor']

// Mice are where the others' mice are on the canvas. They move many times a
// second, so they are apart from the rest of it: only they are drawn again.
export function newMice() {
  let all: ReadonlyMap<string, At> = new Map()
  const watchers = new Set<() => void>()
  const set = (next: ReadonlyMap<string, At>) => {
    all = next
    for (const watch of watchers) watch()
  }
  return {
    all: () => all,
    watch: (watcher: () => void) => {
      watchers.add(watcher)
      return () => void watchers.delete(watcher)
    },
    start: (peers: CanvasPeer[]) => set(new Map(peers.map((p) => [p.id, p.cursor]))),
    move: (id: string, at: At) => set(new Map(all).set(id, at)),
  }
}
export type Mice = ReturnType<typeof newMice>
