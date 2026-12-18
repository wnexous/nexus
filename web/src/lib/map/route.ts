// route finds where the cables of the map run: at right angles, around the
// pieces, and each in a lane of its own where cables run along each other, as
// in a tidy tray; where two cross, one goes over the other. It works on a grid
// of lanes a cable's width apart, and looks for the cheapest path on it, where
// turning, going near a piece and sharing a lane cost more than going on.

export type Box = { x0: number; z0: number; x1: number; z1: number }
// A port is where a cable leaves its piece: out is the way it goes from it,
// along z, +1 to the front and -1 to the back.
export type Port = { x: number; z: number; out: 1 | -1 }
export type Leg = { a: Port; b: Port }
export type Point = { x: number; z: number }

const stub = 3.6 // a cable leaves its port straight, this far, before it turns
const turn = 7 // what a turn costs, in steps
const along = 9 // what sharing a lane with another cable costs, a step
const across = 1.5 // and crossing one
const close = 2 // and going near a piece
const inside = 0.6 // and going through a plot that is not its own

const DX = [1, -1, 0, 0]
const DZ = [0, 0, 1, -1]

// lane is how far apart lanes are: a cable's width, or a pipe's.
export function route(legs: Leg[], pieces: Box[], plots: Box[], lane = 1.2): Point[][] {
  const G = lane
  let minX = Infinity
  let minZ = Infinity
  let maxX = -Infinity
  let maxZ = -Infinity
  const grow = (x: number, z: number) => {
    minX = Math.min(minX, x)
    maxX = Math.max(maxX, x)
    minZ = Math.min(minZ, z)
    maxZ = Math.max(maxZ, z)
  }
  for (const l of legs) for (const p of [l.a, l.b]) grow(p.x, p.z)
  for (const b of pieces) {
    grow(b.x0, b.z0)
    grow(b.x1, b.z1)
  }
  if (!legs.length) return []
  minX -= 40
  minZ -= 40
  maxX += 40
  maxZ += 40
  const W = Math.ceil((maxX - minX) / G) + 1
  const H = Math.ceil((maxZ - minZ) / G) + 1
  const N = W * H
  const cx = (x: number) => Math.min(W - 1, Math.max(0, Math.round((x - minX) / G)))
  const cz = (z: number) => Math.min(H - 1, Math.max(0, Math.round((z - minZ) / G)))
  const blocked = new Uint8Array(N)
  const cost = new Float32Array(N)
  const fill = (b: Box, pad: number, f: (i: number) => void) => {
    for (let z = cz(b.z0 - pad); z <= cz(b.z1 + pad); z++) for (let x = cx(b.x0 - pad); x <= cx(b.x1 + pad); x++) f(z * W + x)
  }
  for (const b of plots) fill(b, 0, (i) => (cost[i] += inside))
  for (const b of pieces) fill(b, 2.4, (i) => (cost[i] += close))
  for (const b of pieces) fill(b, 0.6, (i) => (blocked[i] = 1))
  const runH = new Uint16Array(N) // cables that run along x through a cell
  const runV = new Uint16Array(N) // and along z

  // A search: a state is a cell and the way it was entered.
  const g = new Float32Array(N * 4)
  const from = new Int32Array(N * 4)
  const seen = new Uint32Array(N * 4)
  let stamp = 0
  const heapF: number[] = []
  const heapS: number[] = []
  const push = (f: number, s: number) => {
    let i = heapF.length
    heapF.push(f)
    heapS.push(s)
    while (i > 0) {
      const p = (i - 1) >> 1
      if (heapF[p] <= f) break
      heapF[i] = heapF[p]
      heapS[i] = heapS[p]
      i = p
    }
    heapF[i] = f
    heapS[i] = s
  }
  const pop = () => {
    const s = heapS[0]
    const lf = heapF.pop()!
    const ls = heapS.pop()!
    if (heapF.length) {
      let i = 0
      for (;;) {
        const l = i * 2 + 1
        if (l >= heapF.length) break
        const r = l + 1
        const c = r < heapF.length && heapF[r] < heapF[l] ? r : l
        if (heapF[c] >= lf) break
        heapF[i] = heapF[c]
        heapS[i] = heapS[c]
        i = c
      }
      heapF[i] = lf
      heapS[i] = ls
    }
    return s
  }

  const search = (s: number, sd: number, t: number, td: number, win: Box | null) => {
    stamp++
    heapF.length = 0
    heapS.length = 0
    const tx = t % W
    const tz = (t / W) | 0
    const h = (c: number) => Math.abs((c % W) - tx) + Math.abs(((c / W) | 0) - tz)
    const st = s * 4 + sd
    g[st] = 0
    seen[st] = stamp
    from[st] = -1
    push(h(s), st)
    while (heapF.length) {
      const cur = pop()
      const c = cur >> 2
      const d = cur & 3
      if (c === t) return cur
      const gc = g[cur]
      const x = c % W
      const z = (c / W) | 0
      for (let nd = 0; nd < 4; nd++) {
        if ((nd ^ 1) === d) continue // no going back
        const nx = x + DX[nd]
        const nz = z + DZ[nd]
        if (nx < 0 || nz < 0 || nx >= W || nz >= H) continue
        if (win && (nx < win.x0 || nx > win.x1 || nz < win.z0 || nz > win.z1)) continue
        const n = nz * W + nx
        if (blocked[n] && n !== t) continue
        const flat = nd < 2
        let step = 1 + cost[n] + (nd !== d ? turn : 0) + (flat ? runH[n] * along + runV[n] * across : runV[n] * along + runH[n] * across)
        if (n === t && nd !== td) step += turn
        const ns = n * 4 + nd
        const ng = gc + step
        if (seen[ns] === stamp && g[ns] <= ng) continue
        seen[ns] = stamp
        g[ns] = ng
        from[ns] = cur
        push(ng + h(n), ns)
      }
    }
    return -1
  }

  const out: Point[][] = new Array(legs.length)
  // The short cables first: they take the straight ways.
  const order = legs.map((_, i) => i).sort((i, j) => span(legs[i]) - span(legs[j]))
  for (const k of order) {
    const { a, b } = legs[k]
    const sa = { x: a.x, z: a.z + a.out * stub }
    const sb = { x: b.x, z: b.z + b.out * stub }
    const s = cz(sa.z) * W + cx(sa.x)
    const t = cz(sb.z) * W + cx(sb.x)
    // Its own ends are never in its way.
    const wasS = blocked[s]
    const wasT = blocked[t]
    blocked[s] = 0
    blocked[t] = 0
    const sd = a.out > 0 ? 2 : 3
    const td = b.out > 0 ? 3 : 2 // it comes in against the way its port looks
    const pad = 30
    const win = {
      x0: Math.min(cx(sa.x), cx(sb.x)) - pad,
      x1: Math.max(cx(sa.x), cx(sb.x)) + pad,
      z0: Math.min(cz(sa.z), cz(sb.z)) - pad,
      z1: Math.max(cz(sa.z), cz(sb.z)) + pad,
    }
    let end = search(s, sd, t, td, win)
    if (end < 0) end = search(s, sd, t, td, null)
    blocked[s] = wasS
    blocked[t] = wasT
    if (end < 0) {
      out[k] = [a, sa, { x: sa.x, z: sb.z }, sb, b].filter((p, i, l) => i === 0 || p.x !== l[i - 1].x || p.z !== l[i - 1].z)
      continue
    }
    // Back from the end, the cells it went through: where it turned, and
    // which lanes it took.
    const cells: number[] = []
    for (let st = end; st >= 0; st = from[st]) cells.push(st)
    cells.reverse()
    const cell = (c: number) => ({ x: minX + (c % W) * G, z: minZ + ((c / W) | 0) * G })
    const pts: Point[] = [a, cell(s)]
    cells.forEach((st, i) => {
      const c = st >> 2
      const d = st & 3
      if (d < 2) runH[c]++
      else runV[c]++
      // It turns in this cell when it leaves it another way.
      if (i + 1 < cells.length && (cells[i + 1] & 3) !== d) pts.push(cell(c))
    })
    pts.push(cell(t), b)
    out[k] = square(pts, a, b)
  }
  return out
}

function span(l: Leg) {
  return Math.abs(l.a.x - l.b.x) + Math.abs(l.a.z - l.b.z)
}

// square makes every stretch run along x or along z: the corners the grid
// gave, with the first and last stretches on their ports' own x.
function square(pts: Point[], a: Port, b: Port): Point[] {
  const p = pts.map((q) => ({ ...q }))
  // From the port, straight along z, at the port's x, to the first turn.
  let i = 1
  while (i < p.length - 1 && Math.abs(p[i].x - p[1].x) < 1e-6) p[i++].x = a.x
  let j = p.length - 2
  while (j > 0 && Math.abs(p[j].x - p[p.length - 2].x) < 1e-6) p[j--].x = b.x
  // Each corner joins its neighbours at right angles.
  const out: Point[] = [p[0]]
  for (let k = 1; k < p.length; k++) {
    const prev = out[out.length - 1]
    const q = p[k]
    if (prev.x !== q.x && prev.z !== q.z) out.push({ x: prev.x, z: q.z })
    out.push(q)
  }
  // Without the points on a straight stretch, nor twice the same.
  return out.filter((q, k, l) => {
    if (k > 0 && q.x === l[k - 1].x && q.z === l[k - 1].z) return false
    if (k === 0 || k === l.length - 1) return true
    const u = l[k - 1]
    const w = l[k + 1]
    return !((u.x === q.x && q.x === w.x) || (u.z === q.z && q.z === w.z))
  })
}
