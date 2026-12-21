import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { toast } from 'sonner'
import { api, type CanvasItem } from '@/lib/api'

// What is on the canvas, as this browser has it: what it changes shows at
// once and then goes to the server, and can be undone.

export type Patch = Partial<Pick<CanvasItem, 'path' | 'text' | 'color' | 'x' | 'y' | 'w' | 'h' | 'pinned' | 'fit'>>
type Change = Patch & { id: number; front?: boolean }
type Items = Map<number, CanvasItem>

// A step is what is done at once, and undone at once.
type Step = { set?: Change[]; make?: CanvasItem[]; drop?: number[] }
const kept = 100 // steps that can be undone

export function useItems() {
  const client = useQueryClient()
  const [items, setItems] = useState<Items>(new Map())
  const now = useRef(items) // the newest, also before it is drawn
  const past = useRef<Step[]>([])
  const future = useRef<Step[]>([])
  const queue = useRef(Promise.resolve())

  const put = (change: (all: Items) => void) => {
    const next = new Map(now.current)
    change(next)
    now.current = next
    setItems(next)
  }
  const failed = (e: Error) => {
    toast.error(e.message)
    client.invalidateQueries({ queryKey: ['canvas'] })
  }
  const top = () => Math.max(0, ...[...now.current.values()].map((i) => i.z))

  // set changes items, and gives what would put them back.
  const set = (changes: Change[]): Step => {
    const there = changes.filter((c) => now.current.has(c.id))
    const back = there.map((c) => {
      const was = now.current.get(c.id)!
      const keys = Object.keys(c).filter((k) => k !== 'id' && k !== 'front')
      return { id: c.id, ...Object.fromEntries(keys.map((k) => [k, was[k as keyof CanvasItem]])) }
    })
    if (there.length === 0) return {}
    put((all) => {
      for (const { id, front, ...patch } of there) all.set(id, { ...all.get(id)!, ...patch, ...(front && { z: top() + 1 }) })
    })
    api<CanvasItem[]>('PUT', '/canvas/items', { items: there })
      .then((saved) => put((all) => saved.forEach((i) => all.has(i.id) && all.set(i.id, i))))
      .catch(failed)
    return { set: back.filter((b) => Object.keys(b).length > 1) }
  }
  const drop = (ids: number[]): Step => {
    const gone = ids.flatMap((id) => now.current.get(id) ?? [])
    put((all) => gone.forEach((i) => all.delete(i.id)))
    for (const i of gone) api('DELETE', `/canvas/items/${i.id}`).catch(failed)
    return { make: gone }
  }
  const make = async (body: Patch & { kind: CanvasItem['kind'] }) => {
    try {
      const item = await api<CanvasItem>('POST', '/canvas/items', body)
      put((all) => all.set(item.id, item))
      return item
    } catch (e) {
      toast.error((e as Error).message)
      return null
    }
  }

  // run does a step and gives the one that undoes it. What is put back has a
  // new number, which the other steps then know it by.
  const run = async (step: Step): Promise<Step> => {
    // What was pinned since then stays.
    const free = (step.set ?? []).filter((c) => !now.current.get(c.id)?.pinned || c.pinned !== undefined || (c.x ?? c.y ?? c.w ?? c.h) === undefined)
    const back: Step = { ...(free.length > 0 && set(free)), ...(step.drop?.length && drop(step.drop)) }
    for (const was of step.make ?? []) {
      const { kind, path, text, color, x, y, w, h, pinned, fit } = was
      const item = await make({ kind, x, y, w, h, pinned, ...(kind === 'window' ? { path, fit } : { text, color }) })
      if (!item) continue
      back.drop = [...(back.drop ?? []), item.id]
      const known = (id: number) => (id === was.id ? item.id : id)
      for (const steps of [past, future])
        steps.current = steps.current.map((s) => ({
          set: s.set?.map((c) => ({ ...c, id: known(c.id) })),
          drop: s.drop?.map(known),
          make: s.make?.map((i) => ({ ...i, id: known(i.id) })),
        }))
    }
    return back
  }
  const something = (step: Step) => !!(step.set?.length || step.make?.length || step.drop?.length)
  const did = (back: Step) => {
    if (!something(back)) return
    past.current = [...past.current, back].slice(-kept)
    future.current = []
  }
  // turn takes the last step of one side that still does something, and
  // leaves on the other what does the contrary. One at a time.
  const turn = (from: typeof past, to: typeof past) => {
    queue.current = queue.current.then(async () => {
      for (let step = from.current.pop(); step; step = from.current.pop()) {
        const back = await run(step)
        if (!something(back)) continue
        to.current.push(back)
        return
      }
    })
  }

  return {
    items,
    put, // what the server told
    top,
    // change is what a person did; adjust is what follows from something
    // else, and isn't undone.
    change: (...changes: Change[]) => did(set(changes)),
    adjust: (...changes: Change[]) => void set(changes),
    remove: (id: number) => did(drop([id])),
    create: (body: Parameters<typeof make>[0]) =>
      make(body).then((item) => {
        if (item) did({ drop: [item.id] })
        return item
      }),
    undo: () => turn(past, future),
    redo: () => turn(future, past),
  }
}
