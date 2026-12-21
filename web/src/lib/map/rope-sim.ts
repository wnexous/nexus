// The physics of the ropes, apart from what draws them, so that it can run
// in a worker, off the frames of the page: Verlet integration, with the
// length between beads kept, and a grid to find the beads that touch.

export const step = 0.4 // between beads, along the cable: closer than a cable is thick, so none passes between two
const gravity = -70
const pull = 0.06 // how hard a cable is held to its lane, across

export type SimRope = { start: number; count: number; rest: number }

// SimInit is what the physics starts from: the ropes, and of each bead where
// it is, where it lies in its lane (x, z), how thick it is, whether it is
// held, and its rope.
export type SimInit = { ropes: SimRope[]; p: Float32Array; home: Float32Array; r: Float32Array; pin: Uint8Array; owner: Int32Array }

export class Sim {
  readonly p: Float32Array
  private q: Float32Array // where each bead was a step ago
  private home: Float32Array
  private r: Float32Array
  private pin: Uint8Array
  private owner: Int32Array
  private ropes: SimRope[]
  private head = new Int32Array(1 << 14) // the grid: the first bead of each cell
  private next: Int32Array // and, for each bead, the next one in its cell
  private sleep = 240 // frames left before it sleeps; 0 is asleep
  private frames = 0

  // The beads' places are p itself: what moves them moves the array given.
  constructor(s: SimInit) {
    this.p = s.p
    this.q = s.p.slice()
    this.home = s.home
    this.r = s.r
    this.pin = s.pin
    this.owner = s.owner
    this.ropes = s.ropes
    this.next = new Int32Array(s.r.length)
  }

  get awake() {
    return this.sleep > 0
  }

  // tick moves the ropes a frame, while they move. It tells whether they did.
  tick() {
    if (this.sleep <= 0) return false
    const moved = this.step(1 / 60)
    // Still for a third of a second, it sleeps; and after 5 s, however it lies.
    this.frames++
    if (moved < 0.003 || this.frames > 300) this.sleep = Math.min(this.sleep, 20) - 1
    else this.sleep = Math.max(this.sleep, 30)
    return true
  }

  // settle runs the ropes until they lie still, at once.
  settle(steps = 900) {
    for (let i = 0; i < steps && this.step(1 / 60) > 0.001; i++);
    this.sleep = 0
  }

  step(dt: number) {
    const { p, q, pin, r } = this
    const n = this.r.length
    const g = gravity * dt * dt
    for (let i = 0; i < n; i++) {
      if (pin[i]) continue
      const o = i * 3
      for (let a = 0; a < 3; a++) {
        const v = (p[o + a] - q[o + a]) * 0.985
        q[o + a] = p[o + a]
        p[o + a] += v + (a === 1 ? g : 0)
      }
      p[o] += (this.home[i * 2] - p[o]) * pull
      p[o + 2] += (this.home[i * 2 + 1] - p[o + 2]) * pull
    }
    for (let it = 0; it < 4; it++) {
      for (const rope of this.ropes) {
        for (let i = rope.start; i < rope.start + rope.count - 1; i++) this.keep(i, i + 1, rope.rest, 1)
        // A little stiffness, so that a cable bends round, not in kinks.
        for (let i = rope.start; i < rope.start + rope.count - 4; i += 2) this.keep(i, i + 4, rope.rest * 3.9, 0.3)
      }
      if (it % 2 === 1) this.collide()
      // The floor, which holds a bead where it lies.
      for (let i = 0; i < n; i++) {
        const o = i * 3
        if (p[o + 1] < r[i]) {
          p[o + 1] = r[i]
          q[o] = p[o] - (p[o] - q[o]) * 0.3
          q[o + 2] = p[o + 2] - (p[o + 2] - q[o + 2]) * 0.3
        }
      }
    }
    let moved = 0
    for (let i = 0; i < n * 3; i++) moved = Math.max(moved, Math.abs(p[i] - q[i]))
    return moved
  }

  // keep holds two beads at a distance, by stiffness k.
  private keep(i: number, j: number, rest: number, k: number) {
    const { p, pin } = this
    const a = i * 3
    const b = j * 3
    const dx = p[b] - p[a]
    const dy = p[b + 1] - p[a + 1]
    const dz = p[b + 2] - p[a + 2]
    const d = Math.sqrt(dx * dx + dy * dy + dz * dz) || 1e-6
    if (k < 1 && d >= rest) return // only against bending tight
    const f = ((d - rest) / d) * k
    const wi = pin[i] ? 0 : pin[j] ? 1 : 0.5
    const wj = pin[j] ? 0 : pin[i] ? 1 : 0.5
    p[a] += dx * f * wi
    p[a + 1] += dy * f * wi
    p[a + 2] += dz * f * wi
    p[b] -= dx * f * wj
    p[b + 1] -= dy * f * wj
    p[b + 2] -= dz * f * wj
  }

  // collide parts the beads of different ropes, or far apart on one, that
  // touch: where two cross on the floor, the one above goes up and over.
  private collide() {
    const { p, r, pin, owner, head, next } = this
    const n = r.length
    const cell = 1.6
    const mask = head.length - 1
    const at = (cx: number, cz: number) => (Math.imul(cx, 73856093) ^ Math.imul(cz, 19349663)) & mask
    head.fill(-1)
    for (let i = 0; i < n; i++) {
      const h = at(Math.floor(p[i * 3] / cell), Math.floor(p[i * 3 + 2] / cell))
      next[i] = head[h]
      head[h] = i
    }
    for (let i = 0; i < n; i++) {
      const a = i * 3
      const cx = Math.floor(p[a] / cell)
      const cz = Math.floor(p[a + 2] / cell)
      for (let gx = cx - 1; gx <= cx + 1; gx++)
        for (let gz = cz - 1; gz <= cz + 1; gz++) {
          for (let j = head[at(gx, gz)]; j >= 0; j = next[j]) {
            if (j <= i || (owner[j] === owner[i] && Math.abs(j - i) * step < (r[i] + r[j]) * 1.6)) continue
            const b = j * 3
            let dx = p[b] - p[a]
            let dy = p[b + 1] - p[a + 1]
            let dz = p[b + 2] - p[a + 2]
            const min = r[i] + r[j]
            const d2 = dx * dx + dy * dy + dz * dz
            if (d2 >= min * min) continue
            let d = Math.sqrt(d2) || 1e-6
            // Side by side on the floor, they would push sideways for ever:
            // the one of the later cable goes over.
            if (Math.abs(dy) < min * 0.5 && owner[i] !== owner[j]) {
              const up = owner[j] > owner[i] ? 1 : -1
              dy += up * min * 0.6
              d = Math.hypot(dx, dy, dz)
              dx /= d
              dy /= d
              dz /= d
              d = Math.sqrt(d2)
            } else {
              dx /= d
              dy /= d
              dz /= d
            }
            const push = min - d
            const wi = pin[i] ? 0 : pin[j] ? 1 : 0.5
            const wj = pin[j] ? 0 : pin[i] ? 1 : 0.5
            p[a] -= dx * push * wi
            p[a + 1] -= dy * push * wi
            p[a + 2] -= dz * push * wi
            p[b] += dx * push * wj
            p[b + 1] += dy * push * wj
            p[b + 2] += dz * push * wj
          }
        }
    }
  }
}
