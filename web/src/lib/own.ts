import { useSyncExternalStore } from 'react'
import { keepKept, readKept } from '@/lib/kept'
import { sizeOf, thingOf } from '@/lib/places'

// A person's own windows: over the canvas, only on their screen, where they
// put them, whatever the canvas does. Each device remembers its own.

export type Box = { x: number; y: number; w: number; h: number } // on the screen
export type Own = Box & {
  id: number // the order they came in: a frame that changes place in the page loads again
  path: string // what it shows
  z: number // the highest is in front
  small: boolean // minimised, to the bottom of the screen
  docked: boolean // at the right, beside the canvas
  dock?: number // how wide it is there, if it was changed
}

export const smallest = { w: 320, h: 220 }
const KEY = 'own-windows'
const watchers = new Set<() => void>()

// first is what a device has before anything is kept: the chat, as it was
// when it was the only one.
function first(): Own[] {
  const { docked = false, width = 420, height = 640, bar = 400 } = parse<{ docked?: boolean; width?: number; height?: number; bar?: number }>(readKept('chat-layout'), {})
  const x = window.innerWidth - width - 20
  const y = window.innerHeight - height - 20
  return [{ id: 1, path: '/chat', z: 1, small: readKept('chat-open') !== '1', docked, x, y, w: width, h: height, dock: bar }]
}

function parse<T>(text: string | null, otherwise: T): T {
  try {
    return (JSON.parse(text ?? 'null') as T | null) ?? otherwise
  } catch {
    return otherwise
  }
}

let all: Own[] = (() => {
  const kept = parse<Own[] | null>(readKept(KEY), null)
  return Array.isArray(kept) ? kept : first()
})()

function set(next: Own[]) {
  all = next
  keepKept(KEY, JSON.stringify(all))
  for (const watch of watchers) watch()
}

export const useOwn = () =>
  useSyncExternalStore(
    (changed) => {
      watchers.add(changed)
      return () => watchers.delete(changed)
    },
    () => all,
  )

export const changeOwn = (id: number, changes: Partial<Own>) => set(all.map((w) => (w.id === id ? { ...w, ...changes } : w)))
export const closeOwn = (id: number) => set(all.filter((w) => w.id !== id))
export const minimiseOwn = () => all.some((w) => !w.small) && set(all.map((w) => ({ ...w, small: true })))

const top = () => Math.max(0, ...all.map((w) => w.z))
const alone = () => window.innerWidth < 768 // a phone shows one at a time

// raiseOwn brings one to the front, and back from the bottom of the screen.
export function raiseOwn(id: number, changes: Partial<Own> = {}) {
  const it = all.find((w) => w.id === id)
  if (!it || (!it.small && it.z === top() && Object.keys(changes).length === 0)) return
  set(all.map((w) => (w.id === id ? { ...w, ...changes, small: false, z: top() + 1 } : alone() ? { ...w, small: true } : w)))
}

// dockOwn puts one at the right, in the place of the one that is there.
export const dockOwn = (id: number, docked: boolean) => set(all.map((w) => ({ ...w, docked: w.id === id ? docked : docked ? false : w.docked })))

// openOwn opens a thing in a window of one's own, or goes to the one it has.
export function openOwn(path: string) {
  const thing = thingOf(path)
  const there = all.find((w) => thingOf(w.path) === thing)
  if (there) return raiseOwn(there.id, path !== thing && path !== there.path ? { path } : {})
  const [vw, vh] = [window.innerWidth, window.innerHeight]
  const [w, h] = [Math.min(sizeOf(path)[0], Math.round(vw * 0.7)), Math.min(sizeOf(path)[1], Math.round(vh * 0.8))]
  let [x, y] = [Math.round((vw - w) / 2), Math.round((vh - h) / 2)]
  while (all.some((o) => !o.small && Math.hypot(o.x - x, o.y - y) < 24) && x + w < vw - 32 && y + h < vh - 32) [x, y] = [x + 32, y + 32]
  const id = Math.max(0, ...all.map((o) => o.id)) + 1
  set([...(alone() ? all.map((o) => ({ ...o, small: true })) : all), { id, path, x, y, w, h, z: top() + 1, small: false, docked: false }])
}

// fit is where a window goes on a screen of this size: as it was left, whole
// in it.
export function fit({ x, y, w, h }: Box, vw: number, vh: number): Box {
  const [fw, fh] = [Math.min(Math.max(w, smallest.w), vw), Math.min(Math.max(h, smallest.h), vh)]
  return { x: Math.max(0, Math.min(x, vw - fw)), y: Math.max(0, Math.min(y, vh - fh)), w: fw, h: fh }
}

// resized is a box taken by some of its edges, n, e, s and w, and moved.
export function resized(from: Box, edges: string, dx: number, dy: number, vw: number, vh: number): Box {
  const box = { ...from }
  if (edges.includes('e')) box.w = Math.max(smallest.w, Math.min(from.w + dx, vw - from.x))
  if (edges.includes('s')) box.h = Math.max(smallest.h, Math.min(from.h + dy, vh - from.y))
  if (edges.includes('w')) {
    box.x = Math.max(0, Math.min(from.x + dx, from.x + from.w - smallest.w))
    box.w = from.x + from.w - box.x
  }
  if (edges.includes('n')) {
    box.y = Math.max(0, Math.min(from.y + dy, from.y + from.h - smallest.h))
    box.h = from.y + from.h - box.y
  }
  return box
}

// dockWidth is how wide a window is at the right: as it was left there, or
// else narrow, however wide it is when loose, and never so much that the
// canvas has no room.
export const dockWidth = ({ w, dock }: Own, vw: number) => Math.max(smallest.w, Math.min(dock ?? Math.min(w, 480), vw - 416))
