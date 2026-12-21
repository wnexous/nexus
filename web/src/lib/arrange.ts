// Where things are on the canvas: what an area holds, and how what is
// dragged takes its place by the others.

export type Rect = { x: number; y: number; w: number; h: number }
export type Spot = Rect & { id: string; area?: boolean; pinned?: boolean }

export const GAP = 24 // between one thing and the next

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
