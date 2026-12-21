// Where things are on the canvas: what an area holds, how what is dragged
// takes its place by the others, and how all is put in order.

export type Rect = { x: number; y: number; w: number; h: number }
export type Spot = Rect & { id: string; area?: boolean; pinned?: boolean }

export const GAP = 24 // between one thing and the next
const HEAD = 40 // the name of an area, over it

// isIn tells whether something is of an area: a window or a note with its
// middle there, or a smaller area whole there. The server has the same rule,
// in internal/api/canvas.go.
export function isIn(one: Rect & { area?: boolean }, area: Rect) {
  if (one.area) {
    const whole = one.x >= area.x && one.y >= area.y && one.x + one.w <= area.x + area.w && one.y + one.h <= area.y + area.h
    return whole && one.w * one.h < area.w * area.h
  }
  const [x, y] = [one.x + one.w / 2, one.y + one.h / 2]
  return x >= area.x && x <= area.x + area.w && y >= area.y && y <= area.y + area.h
}

export type Guide = { x1: number; y1: number; x2: number; y2: number }

// snap is how much more what is dragged moves to be in line with something
// near, or a gap away from it, and the lines that show it. reach is how near
// it has to be.
export function snap(moving: Rect & { area?: boolean }, still: (Rect & { area?: boolean })[], reach: number) {
  const near = (from: number, size: number, otherFrom: number, otherSize: number) =>
    from < otherFrom + otherSize + 2 * GAP && otherFrom < from + size + 2 * GAP
  // The moves that would put it in its place by each of them, in one direction.
  const moves = (at: 'x' | 'y') => {
    const size = at === 'x' ? 'w' : 'h'
    const across = at === 'x' ? 'y' : 'x'
    const wide = at === 'x' ? 'h' : 'w'
    const [from, long] = [moving[at], moving[size]]
    let best: number | null = null
    const give = (to: number) => {
      const move = to - from
      if (Math.abs(move) <= reach && (best === null || Math.abs(move) < Math.abs(best))) best = move
    }
    for (const o of still) {
      const end = o[at] + o[size]
      if (o.area && isIn(moving, o)) {
        give(o[at] + GAP)
        give(end - GAP - long)
        continue
      }
      give(o[at])
      give(end - long)
      give(o[at] + (o[size] - long) / 2)
      if (near(moving[across], moving[wide], o[across], o[wide])) {
        give(end + GAP)
        give(o[at] - GAP - long)
      }
    }
    return best
  }
  const dx = moves('x')
  const dy = moves('y')
  const to = { ...moving, x: moving.x + (dx ?? 0), y: moving.y + (dy ?? 0) }
  const guides: Guide[] = []
  const same = (a: number, b: number) => Math.abs(a - b) < 0.5
  const points = (from: number, size: number) => [from, from + size / 2, from + size]
  for (const o of still) {
    // Its edge with the other's same edge, or the middles.
    if (dx !== null)
      points(to.x, to.w).forEach((x, i) => {
        if (same(x, points(o.x, o.w)[i])) guides.push({ x1: x, x2: x, y1: Math.min(to.y, o.y), y2: Math.max(to.y + to.h, o.y + o.h) })
      })
    if (dy !== null)
      points(to.y, to.h).forEach((y, i) => {
        if (same(y, points(o.y, o.h)[i])) guides.push({ y1: y, y2: y, x1: Math.min(to.x, o.x), x2: Math.max(to.x + to.w, o.x + o.w) })
      })
  }
  return { dx: dx ?? 0, dy: dy ?? 0, guides }
}

type Block = Spot & { holds: Block[]; stays: boolean; head: number }

// arrange puts everything in rows, in the order it is read now, with nothing
// over anything: what is in an area stays in it, and the area takes the size
// of what it has. What is pinned stays where it is, and so does an area with
// something pinned in it. It gives only what changes.
export function arrange(spots: Spot[]): (Rect & { id: string })[] {
  const blocks = new Map(spots.map((s): [string, Block] => [s.id, { ...s, holds: [], stays: !!s.pinned, head: s.area ? HEAD : 0 }]))
  const areas = [...blocks.values()].filter((b) => b.area).sort((a, b) => a.w * a.h - b.w * b.h)
  const loose: Block[] = []
  for (const b of blocks.values()) {
    const home = areas.find((a) => a !== b && isIn(b, a)) // the smallest it is in
    if (home) home.holds.push(b)
    else loose.push(b)
  }
  const fixed = (b: Block): boolean => (b.stays = b.holds.map(fixed).some(Boolean) || b.stays)
  loose.forEach(fixed)

  // The size an area takes, with what it has put in its place, from its corner.
  const settle = (b: Block) => {
    if (b.stays || b.holds.length === 0) return
    b.holds.forEach(settle)
    const { w, h } = rows(b.holds, 0, 0, [])
    b.w = w + 2 * GAP
    b.h = h + 2 * GAP
  }
  loose.filter((b) => !b.stays).forEach(settle)
  const free = loose.filter((b) => !b.stays)
  if (free.length > 0) {
    const [left, top] = [Math.min(...free.map((b) => b.x)), Math.min(...free.map((b) => b.y - b.head))]
    rows(free, left, top, loose.filter((b) => b.stays))
  }

  // What an area holds was placed from its corner.
  const place = (b: Block) => {
    if (b.stays) return
    for (const one of b.holds) {
      one.x += b.x + GAP
      one.y += b.y + GAP
      place(one)
    }
  }
  loose.forEach(place)
  return spots.flatMap((was) => {
    const { x, y, w, h, id } = blocks.get(was.id)!
    const moved = [x - was.x, y - was.y, w - was.w, h - was.h].some((d) => Math.abs(d) > 0.5)
    return moved ? [{ id, x, y, w, h }] : []
  })
}

// rows places the blocks in rows from a corner, around what stays, and gives
// how much room they took.
function rows(blocks: Block[], left: number, top: number, around: Block[]) {
  // As they are read: those that start above the middle of the first one of
  // a row are in it, from left to right.
  const order: Block[] = []
  let rest = [...blocks].sort((a, b) => a.y - b.y || a.x - b.x)
  while (rest.length > 0) {
    const middle = rest[0].y + rest[0].h / 2
    order.push(...rest.filter((b) => b.y < middle || b === rest[0]).sort((a, b) => a.x - b.x))
    rest = rest.filter((b) => !order.includes(b))
  }
  const room = blocks.reduce((sum, b) => sum + (b.w + GAP) * (b.h + b.head + GAP), 0)
  const width = Math.max(Math.sqrt(room * 1.8), ...blocks.map((b) => b.w))
  let [x, y, high, right, bottom] = [left, top, 0, left, top]
  for (const b of order) {
    for (;;) {
      if (x > left && x + b.w > left + width) {
        ;[x, y, high] = [left, y + high + GAP, 0]
      }
      const hit = around.find(
        (o) => x < o.x + o.w + GAP && o.x < x + b.w + GAP && y < o.y + o.h + GAP && o.y - o.head < y + b.head + b.h + GAP,
      )
      if (!hit) break
      // Past it, or under it where it takes the row.
      if (hit.x + hit.w + GAP + b.w <= left + width) x = hit.x + hit.w + GAP
      else [x, y, high] = [left, Math.max(y + high, high ? 0 : hit.y + hit.h) + GAP, 0]
    }
    b.x = x
    b.y = y + b.head
    x += b.w + GAP
    high = Math.max(high, b.head + b.h)
    right = Math.max(right, b.x + b.w)
    bottom = Math.max(bottom, b.y + b.h)
  }
  return { w: right - left, h: bottom - top }
}
