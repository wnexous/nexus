import * as THREE from 'three'
import { Sim, type SimInit, step } from './rope-sim'

// Ropes are the cables of the map as things with weight: each a chain of
// beads held at its two ends, that falls to the floor, lies there, and never
// passes through another cable: where two cross, one goes over. They are
// laid along the path each cable is given, a little above the floor, and
// fall when the map opens; a soft pull keeps each in its lane, so they stay
// in order; once still, they sleep until the map is drawn again. They fall
// in a worker (rope-sim.ts), and only what is drawn is moved here; drawn
// again, a rope whose lane is the same lies where it lay.

type Rope = { id: string; start: number; count: number; r: number; dotted: boolean; hidden: boolean; off: boolean; rest: number }

const lift = 1.2 // how high cables are laid before they fall
const slack = 1.002 // how much longer than its path a cable is
const beadEvery = 6 // a dotted cable shows one bead in so many
const jointEvery = 3 // a ball on one bead in so many, to round the bends
const pickEvery = 4 // what a click finds spans so many beads

export type RopeColors = { wire: THREE.Color; wireHi: THREE.Color; bead: THREE.Color; beadHi: THREE.Color }

// Layout is where each rope lay, by its id: its lane, and its beads.
export type Layout = Map<string, { home: Float32Array; p: Float32Array }>

export class Ropes {
  readonly group = new THREE.Group()
  private ropes: Rope[] = []
  private build: { x: number; y: number; z: number; r: number; pin: boolean }[] = []
  private home = new Float32Array(0) // where each bead lies in its lane: x, z
  private p = new Float32Array(0) // where each bead is
  private r = new Float32Array(0)
  private pin = new Uint8Array(0)
  private owner = new Int32Array(0) // the rope of each bead
  private sim: Sim | null = null // the physics, here, when no worker runs it
  private worker: Worker | null = null
  private fresh: Float32Array | null = null // the beads the worker sent last, not yet drawn
  private awake = false
  private resting = false // the worker sent its last
  private was: Layout // where the ropes lay before the map was drawn again
  private solid: THREE.InstancedMesh | null = null // a cylinder between two beads
  private joints: THREE.InstancedMesh | null = null // a ball on each bead of a solid rope
  private beads: THREE.InstancedMesh | null = null // the beads of a dotted rope
  private hits: THREE.InstancedMesh | null = null // thicker, never drawn: what a click finds
  private segOwner: number[] = []
  private pickOwner: number[] = []
  private jointOwner: number[] = []
  private beadOwner: number[] = []
  private trash: { dispose(): void }[] = []
  private colors: RopeColors

  constructor(colors: RopeColors, was: Layout = new Map()) {
    this.colors = colors
    this.was = was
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
    this.r = new Float32Array(n)
    this.pin = new Uint8Array(n)
    this.owner = new Int32Array(n)
    this.home = new Float32Array(n * 2)
    this.build.forEach((b, i) => {
      this.home.set([b.x, b.z], i * 2)
      this.p.set([b.x, b.y, b.z], i * 3)
      this.r[i] = b.r
      this.pin[i] = b.pin ? 1 : 0
    })
    this.ropes.forEach((rope, k) => this.owner.fill(k, rope.start, rope.start + rope.count))
    this.build = []
    // A rope in the same lane as before lies where it lay, and does not fall
    // again: if all do, nothing moves.
    let kept = 0
    for (const rope of this.ropes) {
      const was = this.was.get(rope.id)
      const home = this.home.subarray(rope.start * 2, (rope.start + rope.count) * 2)
      if (!was || was.home.length !== home.length || home.some((v, i) => Math.abs(v - was.home[i]) > 0.01)) continue
      this.p.set(was.p, rope.start * 3)
      kept++
    }
    this.was = new Map()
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
    this.sync()
    this.awake = kept < this.ropes.length
  }

  // tick moves what is drawn to where the ropes are, while they move. It
  // tells whether they did this frame. The first starts them falling, in a worker if
  // the browser has one, or else here, a step each frame.
  tick() {
    if (!this.awake) return false
    if (!this.sim && !this.worker) this.start()
    if (this.worker) {
      const p = this.fresh
      if (!p) return false
      this.fresh = null
      this.p.set(p)
      if (this.resting) this.awake = false
    } else if (!this.sim!.tick()) {
      this.awake = false
      return false
    }
    this.sync()
    return true
  }

  private start() {
    const init: SimInit = { ropes: this.ropes.map(({ start, count, rest }) => ({ start, count, rest })), p: this.p, home: this.home, r: this.r, pin: this.pin, owner: this.owner }
    try {
      const w = new Worker(new URL('./rope-worker.ts', import.meta.url), { type: 'module' })
      w.onmessage = (e: MessageEvent<{ p: Float32Array; awake: boolean }>) => {
        this.fresh = e.data.p
        if (e.data.awake) return
        this.resting = true
        w.terminate()
      }
      // A worker that fails goes on here, from where the beads are.
      w.onerror = () => {
        w.terminate()
        if (this.worker === w) this.worker = null
        this.sim = new Sim(init)
      }
      w.postMessage({ ...init, p: this.p.slice() })
      this.worker = w
    } catch {
      this.sim = new Sim(init)
    }
  }

  // settle lays the ropes still at once, here, to look at them closely.
  settle(steps = 900) {
    this.worker?.terminate()
    this.worker = null
    this.sim = new Sim({ ropes: this.ropes, p: this.p, home: this.home, r: this.r, pin: this.pin, owner: this.owner })
    this.sim.settle(steps)
    this.awake = false
    this.sync()
  }

  // layout is where every rope lies now, to lay them there again.
  layout(): Layout {
    const out: Layout = new Map()
    for (const rope of this.ropes)
      out.set(rope.id, {
        home: this.home.slice(rope.start * 2, (rope.start + rope.count) * 2),
        p: this.p.slice(rope.start * 3, (rope.start + rope.count) * 3),
      })
    return out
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
    this.worker?.terminate()
    for (const x of this.trash) x.dispose()
    for (const im of [this.solid, this.joints, this.beads, this.hits]) im?.dispose()
  }
}
