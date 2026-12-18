import * as THREE from 'three'

// Ropes are the cables of the map as things with weight: each a chain of
// beads held at its two ends, that falls to the floor, lies there, and never
// passes through another cable: where two cross, one goes over. They are
// laid along the path each cable is given, a little above the floor, and
// fall when the map opens; a soft pull keeps each in its lane, so they stay
// in order; once still, they sleep until the map is drawn again. Verlet
// integration, with the length between beads kept, and a grid to find the
// beads that touch.

type Rope = { id: string; start: number; count: number; r: number; dotted: boolean; hidden: boolean; off: boolean; rest: number }

const step = 0.4 // between beads, along the cable: closer than a cable is thick, so none passes between two
const gravity = -70
const lift = 1.2 // how high cables are laid before they fall
const slack = 1.002 // how much longer than its path a cable is
const beadEvery = 6 // a dotted cable shows one bead in so many
const jointEvery = 3 // a ball on one bead in so many, to round the bends
const pickEvery = 4 // what a click finds spans so many beads
const pull = 0.06 // how hard a cable is held to its lane, across

export type RopeColors = { wire: THREE.Color; wireHi: THREE.Color; bead: THREE.Color; beadHi: THREE.Color }

export class Ropes {
  readonly group = new THREE.Group()
  private ropes: Rope[] = []
  private build: { x: number; y: number; z: number; r: number; pin: boolean }[] = []
  private home = new Float32Array(0) // where each bead lies in its lane: x, z
  private p = new Float32Array(0) // where each bead is
  private q = new Float32Array(0) // where it was a step ago
  private r = new Float32Array(0)
  private pin = new Uint8Array(0)
  private owner = new Int32Array(0) // the rope of each bead
  private sleep = 0 // frames left before it sleeps; 0 is asleep
  private frames = 0
  private solid: THREE.InstancedMesh | null = null // a cylinder between two beads
  private joints: THREE.InstancedMesh | null = null // a ball on each bead of a solid rope
  private beads: THREE.InstancedMesh | null = null // the beads of a dotted rope
  private hits: THREE.InstancedMesh | null = null // thicker, never drawn: what a click finds
  private head = new Int32Array(1 << 14) // the grid: the first bead of each cell
  private next = new Int32Array(0) // and, for each bead, the next one in its cell
  private segOwner: number[] = []
  private pickOwner: number[] = []
  private jointOwner: number[] = []
  private beadOwner: number[] = []
  private trash: { dispose(): void }[] = []
  private colors: RopeColors

  constructor(colors: RopeColors) {
    this.colors = colors
  }

  // add lays a rope along a path, held at both of its ends. humps are where
  // it lies over another cable, and how high: there it is laid over it, and
  // it is as long as that takes.
  // A hidden rope is not drawn here, as a hose whose glass the map draws
  // round its beads; ends are how high its two ends are held, if not on the
  // floor.
  add(
    id: string,
    curve: THREE.Curve<THREE.Vector3>,
    o: { radius: number; dotted: boolean; hidden?: boolean; ends?: [number, number]; humps?: { x: number; z: number; h: number }[] },
  ) {
    const length = curve.getLength()
    const count = Math.max(3, Math.round(length / step) + 1)
    const start = this.build.length
    const fall = lift + (this.ropes.length % 9) * 0.45 // not all at once: one lands on another
    const height = (x: number, z: number) => {
      let y = 0
      for (const h of o.humps ?? []) {
        const w = 1.5 + h.h * 2.2
        const d = Math.hypot(x - h.x, z - h.z)
        if (d < w) y = Math.max(y, h.h * 0.5 * (1 + Math.cos((Math.PI * d) / w)))
      }
      return y
    }
    let along = 0
    let last: THREE.Vector3 | null = null
    for (let i = 0; i < count; i++) {
      const v = curve.getPointAt(i / (count - 1))
      const end = i === 0 || i === count - 1
      const y = end && o.ends ? o.ends[i === 0 ? 0 : 1] : o.radius + (end ? 0 : height(v.x, v.z))
      const at = new THREE.Vector3(v.x, y, v.z)
      if (last) along += at.distanceTo(last)
      last = at
      this.build.push({ x: v.x, y: y + (end ? 0 : fall * Math.sin((Math.PI * i) / (count - 1)) ** 0.25), z: v.z, r: o.radius, pin: end })
    }
    // A little longer than its path, over what it crosses.
    this.ropes.push({ id, start, count, r: o.radius, dotted: o.dotted, hidden: !!o.hidden, off: false, rest: (along / (count - 1)) * slack })
    return this.ropes.length - 1
  }

  // finish makes what is drawn, once every rope is added.
  finish(m: { wire: THREE.Material; bead: THREE.Material }) {
    const n = this.build.length
    this.p = new Float32Array(n * 3)
    this.q = new Float32Array(n * 3)
    this.r = new Float32Array(n)
    this.pin = new Uint8Array(n)
    this.owner = new Int32Array(n)
    this.home = new Float32Array(n * 2)
    this.next = new Int32Array(n)
    this.build.forEach((b, i) => {
      this.home.set([b.x, b.z], i * 2)
      this.p.set([b.x, b.y, b.z], i * 3)
      this.q.set([b.x, b.y, b.z], i * 3)
      this.r[i] = b.r
      this.pin[i] = b.pin ? 1 : 0
    })
    this.ropes.forEach((rope, k) => this.owner.fill(k, rope.start, rope.start + rope.count))
    this.build = []
    for (const [k, rope] of this.ropes.entries()) {
      if (rope.hidden) continue
      for (let i = 0; i < rope.count - 1; i++) this.segOwner.push(k)
      for (let i = 0; i < rope.count - 1; i += pickEvery) this.pickOwner.push(k)
      if (rope.dotted) {
        for (let i = 0; i < rope.count; i += beadEvery) this.beadOwner.push(k)
      } else for (let i = 0; i < rope.count; i += jointEvery) this.jointOwner.push(k)
    }
    const solidSegs = this.segOwner.filter((k) => !this.ropes[k].dotted).length
    const cylinder = new THREE.CylinderGeometry(1, 1, 1, 10, 1, true)
    const ball = new THREE.SphereGeometry(1, 10, 8)
    const fat = new THREE.CylinderGeometry(1, 1, 1, 6, 1, true)
    this.trash.push(cylinder, ball, fat)
    const make = (geo: THREE.BufferGeometry, mat: THREE.Material, count: number) => {
      const im = new THREE.InstancedMesh(geo, mat, Math.max(1, count))
      im.count = count
      im.castShadow = true
      im.receiveShadow = true
      im.frustumCulled = false
      this.group.add(im)
      return im
    }
    this.solid = make(cylinder, m.wire, solidSegs)
    this.joints = make(ball, m.wire, this.jointOwner.length)
    this.beads = make(ball, m.bead, this.beadOwner.length)
    this.hits = make(fat, m.wire, this.pickOwner.length)
    this.hits.visible = false
    this.paint(() => false)
    this.sleep = 240
    this.sync()
  }

  // settle runs the ropes until they lie still, at once.
  settle(steps = 900) {
    for (let i = 0; i < steps && this.step(1 / 60) > 0.001; i++);
    this.sync()
  }

  get picker() {
    return this.hits
  }

  // idOf is the rope a click on the picker found.
  idOf(instance: number) {
    const k = this.pickOwner[instance]
    return k === undefined ? null : this.ropes[k].id
  }

  // paint colours each rope by whether it is lit.
  paint(lit: (id: string) => boolean) {
    const on = this.ropes.map((r) => lit(r.id))
    const { wire, wireHi, bead, beadHi } = this.colors
    let s = 0
    this.segOwner.forEach((k) => {
      if (!this.ropes[k].dotted) this.solid?.setColorAt(s++, on[k] ? wireHi : wire)
    })
    this.jointOwner.forEach((k, i) => this.joints?.setColorAt(i, on[k] ? wireHi : wire))
    this.beadOwner.forEach((k, i) => this.beads?.setColorAt(i, on[k] ? beadHi : bead))
    for (const im of [this.solid, this.joints, this.beads]) if (im?.instanceColor) im.instanceColor.needsUpdate = true
  }

  // tick moves the ropes, while they move. It tells whether they did.
  tick() {
    if (this.sleep <= 0) return false
    const moved = this.step(1 / 60)
    this.sync()
    // Still for a third of a second, it sleeps; and after 5 s, however it lies.
    this.frames++
    if (moved < 0.003 || this.frames > 300) this.sleep = Math.min(this.sleep, 20) - 1
    else this.sleep = Math.max(this.sleep, 30)
    return true
  }

  private step(dt: number) {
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
    const d = Math.hypot(dx, dy, dz) || 1e-6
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

  // sync puts what is drawn where the beads are.
  // off hides a rope for a while, as when the map draws it elsewhere.
  off(k: number, off: boolean) {
    if (this.ropes[k].off === off) return
    this.ropes[k].off = off
    this.sync()
  }

  private sync() {
    const { p, r } = this
    const none = new THREE.Vector3()
    const m = new THREE.Matrix4()
    const pos = new THREE.Vector3()
    const dir = new THREE.Vector3()
    const quat = new THREE.Quaternion()
    const scale = new THREE.Vector3()
    const up = new THREE.Vector3(0, 1, 0)
    let s = 0
    let h = 0
    let jn = 0
    let bd = 0
    for (const rope of this.ropes) {
      if (rope.hidden) continue
      for (let i = rope.start; i < rope.start + rope.count; i++) {
        const a = i * 3
        if (i < rope.start + rope.count - 1) {
          const b = a + 3
          pos.set((p[a] + p[b]) / 2, (p[a + 1] + p[b + 1]) / 2, (p[a + 2] + p[b + 2]) / 2)
          dir.set(p[b] - p[a], p[b + 1] - p[a + 1], p[b + 2] - p[a + 2])
          const len = dir.length() || 1e-6
          quat.setFromUnitVectors(up, dir.divideScalar(len))
          if (!rope.dotted) {
            m.compose(pos, quat, rope.off ? none : scale.set(r[i], len, r[i]))
            this.solid!.setMatrixAt(s++, m)
          }
        }
        if (i < rope.start + rope.count - 1 && (i - rope.start) % pickEvery === 0) {
          const b = Math.min(i + pickEvery, rope.start + rope.count - 1) * 3
          pos.set((p[a] + p[b]) / 2, (p[a + 1] + p[b + 1]) / 2, (p[a + 2] + p[b + 2]) / 2)
          dir.set(p[b] - p[a], p[b + 1] - p[a + 1], p[b + 2] - p[a + 2])
          const len = dir.length() || 1e-6
          quat.setFromUnitVectors(up, dir.divideScalar(len))
          m.compose(pos, quat, rope.off ? none : scale.set(1.4, len, 1.4))
          this.hits!.setMatrixAt(h++, m)
        }
        if (rope.dotted) {
          if ((i - rope.start) % beadEvery === 0) {
            m.compose(pos.set(p[a], p[a + 1], p[a + 2]), quat.identity(), rope.off ? none : scale.setScalar(r[i]))
            this.beads!.setMatrixAt(bd++, m)
          }
        } else if ((i - rope.start) % jointEvery === 0) {
          m.compose(pos.set(p[a], p[a + 1], p[a + 2]), quat.identity(), rope.off ? none : scale.setScalar(r[i]))
          this.joints!.setMatrixAt(jn++, m)
        }
      }
    }
    for (const im of [this.solid, this.joints, this.beads, this.hits]) {
      if (!im) continue
      im.instanceMatrix.needsUpdate = true
      im.computeBoundingSphere()
    }
  }

  // points are where a rope's beads are, one in so many, its two ends always.
  points(k: number, every = 2) {
    const rope = this.ropes[k]
    const out: THREE.Vector3[] = []
    for (let i = 0; i < rope.count; i += every) {
      const a = (rope.start + i) * 3
      out.push(new THREE.Vector3(this.p[a], this.p[a + 1], this.p[a + 2]))
    }
    if ((rope.count - 1) % every) {
      const a = (rope.start + rope.count - 1) * 3
      out.push(new THREE.Vector3(this.p[a], this.p[a + 1], this.p[a + 2]))
    }
    return out
  }

  // path is a rope as a line to run light along.
  path(k: number) {
    const rope = this.ropes[k]
    const beads = () => this.p
    return {
      getLength() {
        return rope.rest * (rope.count - 1)
      },
      getPointAt(u: number) {
        const p = beads()
        const f = Math.min(rope.count - 1.0001, Math.max(0, u * (rope.count - 1)))
        const i = rope.start + Math.floor(f)
        const t = f - Math.floor(f)
        const a = i * 3
        const b = a + 3
        return new THREE.Vector3(p[a] + (p[b] - p[a]) * t, p[a + 1] + (p[b + 1] - p[a + 1]) * t + 0.1, p[a + 2] + (p[b + 2] - p[a + 2]) * t)
      },
    }
  }

  dispose() {
    for (const x of this.trash) x.dispose()
    for (const im of [this.solid, this.joints, this.beads, this.hits]) im?.dispose()
  }
}
