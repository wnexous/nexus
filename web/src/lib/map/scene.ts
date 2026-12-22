import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { RoundedBoxGeometry } from 'three/addons/geometries/RoundedBoxGeometry.js'
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js'
import { mergeGeometries } from 'three/addons/utils/BufferGeometryUtils.js'
import { t } from '@/lib/i18n'
import { hash } from '@/lib/marks'
import { type Layout, Ropes } from './ropes'
import { tube } from './tube'
import { type Box, type Point, type Port, route } from './route'

// The map of an agent: everything it is connected to, and what those are
// connected to. Each thing is the icon of its tab in Nexus, in 3D: the motor
// is the chip, the provider the plug, a memory a memory card, an environment
// its plot, a browser a monitor with its page, a skill the sparkle. An agent
// is a block, a machine with its mark on top and its screen in front, where
// the events come in. Each environment is a fenced plot on the floor, with who works
// there inside it, and the events come from the events machine, in front, down a
// glass hose to every agent. Every piece can be moved, and cables pulled from one
// to another. The page gives the things and what happens now; this draws them,
// and tells the page what was clicked, connected and moved.

export type Kind = 'agent' | 'engine' | 'provider' | 'env' | 'memory' | 'browser' | 'hub'

// An agent as the floor draws it: its mark's colour (0 to 7), what its modules
// come from, the address of its photo, or "", and its motor.
export type MapAgent = { slug: string; color: number; seed: string; photo: string; engine: string | null }
export type MapEngine = { slug: string; provider: string | null }
// homes: who works there; agents: who else may use it; all: every agent may.
export type MapEnv = { slug: string; enabled: boolean; homes: string[]; agents: string[]; all: boolean }
export type MapMemory = { folder: string; name: string; files: number; tokens: string; updated: string; plugged: string[] }
export type MapBrowser = { slug: string; agents: string[]; all: boolean }

// Everything in Nexus that the floor shows.
export type MapInput = {
  agents: MapAgent[]
  engines: MapEngine[]
  providers: string[]
  environments: MapEnv[]
  memories: MapMemory[]
  browsers: MapBrowser[]
  // Where pieces were moved to, by their ids: an environment by the middle
  // of its plot. The others the map places itself.
  places: Record<string, { x: number; z: number }>
}
// Where a piece stands, as the page keeps it.
export type MapPlace = { item: string; x: number; z: number }

// A thing on the floor, for the page: el is where it draws the thing's
// label, and links are the ids of the things it is wired to.
export type MapItem = { id: string; kind: Kind; key: string; el: HTMLElement; links: string[] }

// What an agent's monitor shows: how it is, in a word and a line, and the
// latest events it got (in) and sent (out), with how long ago.
export type AgentScreen = { on: boolean; alert: boolean; word: string; detail: string; feed: { way: 'in' | 'out'; type: string; ago: string }[] }

// What happens now.
export type MapLive = {
  running: string[] // agents whose turn runs
  thinking: string[] // motors that think, for any of their agents
  driving: string[] // "<browser>:<agent>": an agent drives a browser
  busy: string[] // "<environment>:<agent>": a command of an agent runs there
}

type Thing = { id: string; kind: Kind; key: string; group: THREE.Group; pos: THREE.Vector3; wrap: HTMLDivElement; el: HTMLDivElement; links: Set<string> }
// A cable, between two things: what a click chooses, and what light runs on.
// A cable: what it joins (its ports, a at ids[0] and b at ids[1]), its rope,
// and how thick it is.
type Wire = { id: string; ids: [string, string]; rope: number; a: Port; b: Port; r: number; dotted: boolean }
// Linker is what the page says of a cable dragged from one piece to another:
// whether it can go there, and what to do when it is let go there.
// While a cable is dragged, it is told what from, and how many pieces it can
// go to; and null when it is let go.
export type Linker = { can: (from: string, to: string) => boolean; drop: (from: string, to: string) => void; dragging?: (d: { from: string; targets: number } | null) => void }
// A line light runs along.
type Line = { getPointAt(u: number): THREE.Vector3; getLength(): number }
type Flow0 = { n: number; on: string; back?: boolean; off?: number }
type Flow = { mesh: THREE.Mesh; curve: Line; len: number; u: number; back: boolean; on: string; ids: string[]; soft: boolean }
type Shot = { mesh: THREE.Mesh; path: THREE.CurvePath<THREE.Vector3>; t0: number; d: number; into: string | null }
type Fly = { t0: number; d: number; fromT: THREE.Vector3; toT: THREE.Vector3; fromP: THREE.Vector3; toP: THREE.Vector3 }

// The label over a thing. The page fills it; its state is in data attributes.
// From far, a label is only its icon, unless it is hovered, chosen or
// wired to what is chosen (data-lit).
const labelClass =
  'lb group/lb relative glass-float pointer-events-auto flex -translate-y-[80%] cursor-grab items-center gap-2 rounded-2xl py-1.5 pr-3 pl-1.5 whitespace-nowrap ' +
  'transition-[opacity,background-color] duration-200 data-hot:bg-[rgb(52_52_58/0.9)] data-dim:opacity-25 ' +
  'data-sel:outline-[1.5px] data-sel:outline-paper data-sel:outline-solid max-sm:gap-1.5 max-sm:rounded-xl max-sm:py-1 max-sm:pr-2 max-sm:pl-1 ' +
  // dragging a cable: what it can go to stands out, the rest fades
  'data-target:outline-[1.5px] data-target:outline-paper/80 data-target:outline-dashed [[data-linking]_&:not([data-target])]:opacity-20 ' +
  '[[data-far]_&:not([data-hot]):not([data-sel]):not([data-lit]):not([data-target])]:p-1 [[data-far]_&:not([data-hot]):not([data-sel]):not([data-lit]):not([data-target])]:gap-0 ' +
  // names hidden: only what is hovered, chosen or wired to it keeps its own
  '[[data-quiet]_&:not([data-hot]):not([data-sel]):not([data-lit]):not([data-target])]:hidden'

const V = (x = 0, y = 0, z = 0) => new THREE.Vector3(x, y, z)
const X = V(1, 0, 0)

// An environment is a plot on the floor, fenced, with its corners rounded.
type Plot = { x0: number; z0: number; x1: number; z1: number; item: string }
const plotCorner = 6
// An agent's ports: the face of its dock in front, where its events pipe and
// its motor's cable come in, and of its panel behind, where the cables to
// what it has go out; how far each is from its middle.
const dockZ = 11.2
const backZ = -10.6
// How much of the floor each piece takes, around where it stands: half its
// width, and from how far behind to how far in front.
const sizes: Record<Kind, [number, number, number]> = {
  agent: [10.5, backZ, 12.2],
  engine: [10.5, -10.5, 10.5],
  provider: [6.5, -7, 6.5],
  memory: [10.5, -3, 3.2],
  browser: [14, -3.2, 3.6],
  env: [0.8, -0.8, 0.8],
  hub: [14, -8, 8], // its width grows with the agents it feeds
}
const tijolo = '#e38b7f' // what stops: a failed turn
const hubDepth = 16 // of the events machine
const boxAt = (kind: Kind, x: number, z: number): Box => {
  const [hx, z0, z1] = sizes[kind]
  return { x0: x - hx, x1: x + hx, z0: z + z0, z1: z + z1 }
}
// outline is the edge of a plot, as points a little apart, all round.
function outline(p: Plot, step = 0.25) {
  const { x0, x1, z0, z1 } = p
  const r = plotCorner
  const out: THREE.Vector2[] = []
  const line = (ax: number, az: number, bx: number, bz: number) => {
    const n = Math.max(1, Math.ceil(Math.hypot(bx - ax, bz - az) / step))
    for (let i = 0; i < n; i++) out.push(new THREE.Vector2(ax + ((bx - ax) * i) / n, az + ((bz - az) * i) / n))
  }
  const arc = (cx: number, cz: number, a0: number, a1: number) => {
    const n = Math.max(1, Math.ceil((Math.abs(a1 - a0) * r) / step))
    for (let i = 0; i < n; i++) {
      const a = a0 + ((a1 - a0) * i) / n
      out.push(new THREE.Vector2(cx + r * Math.cos(a), cz + r * Math.sin(a)))
    }
  }
  const D = Math.PI / 2
  line(x0 + r, z1, x1 - r, z1)
  arc(x1 - r, z1 - r, D, 0)
  line(x1, z1 - r, x1, z0 + r)
  arc(x1 - r, z0 + r, 0, -D)
  line(x1 - r, z0, x0 + r, z0)
  arc(x0 + r, z0 + r, -D, -2 * D)
  line(x0, z0 + r, x0, z1 - r)
  arc(x0 + r, z1 - r, 2 * D, D)
  return out
}
const ease = (x: number) => (x < 0.5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2)

// The kit of a mark, as in components/brand.tsx: which module each of the
// four cells has, from a name.
function cells(name: string) {
  const h = hash(name)
  const out = [0, 1, 2, 3].map((i) => (h >>> (i * 3)) & 7)
  if (out.filter((c) => c < 6).length < 2) out[h % 4] = 4
  return out
}

// crossing is where two straight stretches on the floor cross, one along x
// and the other along z, away from their ends; null if they don't.
function crossing(a0: THREE.Vector3, a1: THREE.Vector3, b0: THREE.Vector3, b1: THREE.Vector3) {
  const along = (p: THREE.Vector3, q: THREE.Vector3) => Math.abs(p.z - q.z) < 1e-6 // along x
  if (along(a0, a1) === along(b0, b1)) return null
  const [h0, h1, v0, v1] = along(a0, a1) ? [a0, a1, b0, b1] : [b0, b1, a0, a1]
  const x = v0.x
  const z = h0.z
  const inside = (t: number, p: number, q: number) => t > Math.min(p, q) + 0.8 && t < Math.max(p, q) - 0.8
  return inside(x, h0.x, h1.x) && inside(z, v0.z, v1.z) ? new THREE.Vector3(x, 0, z) : null
}

function canvasTexture(w: number, h: number, draw: (g: CanvasRenderingContext2D, w: number, h: number) => void) {
  const c = document.createElement('canvas')
  c.width = w
  c.height = h
  draw(c.getContext('2d')!, w, h)
  const t = new THREE.CanvasTexture(c)
  t.colorSpace = THREE.SRGBColorSpace
  t.anisotropy = 8
  return t
}

function roundRect(x: number, y: number, w: number, h: number, r: number) {
  const s = new THREE.Shape()
  s.moveTo(x + r, y)
  s.lineTo(x + w - r, y)
  s.quadraticCurveTo(x + w, y, x + w, y + r)
  s.lineTo(x + w, y + h - r)
  s.quadraticCurveTo(x + w, y + h, x + w - r, y + h)
  s.lineTo(x + r, y + h)
  s.quadraticCurveTo(x, y + h, x, y + h - r)
  s.lineTo(x, y + r)
  s.quadraticCurveTo(x, y, x + r, y)
  return s
}

function materials() {
  return {
    body: new THREE.MeshStandardMaterial({ color: 0x2c2c33, roughness: 0.42, metalness: 0.25 }),
    body2: new THREE.MeshStandardMaterial({ color: 0x3d3d45, roughness: 0.4, metalness: 0.25 }),
    steel: new THREE.MeshStandardMaterial({ color: 0xa4a4ae, roughness: 0.28, metalness: 0.85 }),
    paper: new THREE.MeshStandardMaterial({ color: 0xe9e9ee, roughness: 0.45, metalness: 0.05 }),
    dark: new THREE.MeshStandardMaterial({ color: 0x141418, roughness: 0.6 }),
    light: new THREE.MeshBasicMaterial({ color: 0xffffff }),
    lightOut: new THREE.MeshBasicMaterial({ color: 0x9a9aa2 }),
    off: new THREE.MeshBasicMaterial({ color: 0x3a3a40 }),
    wire: new THREE.MeshStandardMaterial({ color: 0x4a4a52, roughness: 0.45, metalness: 0.25 }),
    wireHi: new THREE.MeshStandardMaterial({ color: 0xa0a0a8, roughness: 0.4, emissive: 0x2a2a30 }),
    rope: new THREE.MeshStandardMaterial({ color: 0xffffff, roughness: 0.5, metalness: 0.2 }),
    beadHi: new THREE.MeshStandardMaterial({ color: 0xd8d8de, roughness: 0.4, emissive: 0x2a2a30 }),
    bead: new THREE.MeshStandardMaterial({ color: 0x8a8a92, roughness: 0.5 }),
    glass: new THREE.MeshStandardMaterial({ color: 0xffffff, roughness: 0.08, metalness: 0.1, transparent: true, opacity: 0.16, depthWrite: false }),
    glassHi: new THREE.MeshStandardMaterial({ color: 0xffffff, roughness: 0.08, metalness: 0.1, transparent: true, opacity: 0.3, depthWrite: false, emissive: 0x1a1a1e }),
    shine: new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.3, depthWrite: false }),
    inner: new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.035, side: THREE.BackSide, depthWrite: false }),
    edge: new THREE.LineBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.16 }),
  }
}

export class MapScene {
  private readonly stage: HTMLElement
  private readonly onSelect: (id: string | null) => void
  private readonly onItems: (items: MapItem[]) => void
  private readonly canvas: HTMLCanvasElement
  private readonly layer: HTMLDivElement
  private readonly renderer: THREE.WebGLRenderer
  private readonly labels: CSS2DRenderer
  private readonly scene = new THREE.Scene()
  private readonly camera = new THREE.PerspectiveCamera(34, 1, 1, 4000)
  private readonly controls: OrbitControls
  private readonly key = new THREE.DirectionalLight(0xffffff, 2.1)
  private readonly M = materials()
  private readonly shared: { dispose(): void }[] = []
  private readonly glowTex: THREE.Texture
  private readonly capGeo: THREE.BufferGeometry
  private readonly marks: THREE.Color[]
  private readonly fonts: Promise<unknown>
  private readonly ray = new THREE.Raycaster()
  private readonly resizer: ResizeObserver
  private world: THREE.Group | null = null
  private trash: { dispose(): void }[] = []
  private things = new Map<string, Thing>()
  private wires: Wire[] = []
  private ropes: Ropes | null = null
  private lay: Layout = new Map() // where the cables lay, while the map is drawn again
  private flows: Flow[] = []
  private pipes: THREE.Mesh[] = []
  private shots: Shot[] = []
  private motions: ((t: number, dt: number, level: (key: string) => number) => void)[] = []
  private screensOf: { slug: string; tex: THREE.CanvasTexture }[] = [] // each agent's screen, and the events machine's ('*')
  private screenData: Record<string, AgentScreen> = {}
  private homeOf = new Map<string, string>() // the plot an agent works in, which moves with it
  private boxes: { id: string; box: Box }[] = [] // where each piece stands, on the floor
  private plotBoxes: { id: string; box: Box }[] = []
  private readonly linker: Linker | null
  private readonly placer: ((places: MapPlace[]) => void) | null
  private held = new Set<string>() // the pieces that stand where they were put
  // a piece being moved: what goes with it, from where, and where it would go
  private shift: {
    id: string
    box: Box
    grab: THREE.Vector2
    x: number
    y: number
    on: boolean
    to: THREE.Vector2 | null
    ghost: THREE.Mesh | null
    objs: THREE.Object3D[]
    from: THREE.Vector3[]
    moved: Set<string> // the ids of the pieces that go with it
    // its cables and hoses, drawn where they would run while it moves
    live: { a: Port; b: Port; am: boolean; bm: boolean; r: number; hose: boolean; mesh: THREE.Mesh; inner?: THREE.Mesh }[]
    hidden: { ropes: number[]; meshes: THREE.Mesh[] }
    at: number // when they were last drawn
    red: Map<THREE.Mesh, THREE.Material | THREE.Material[]> // tinted while it is over another piece: what each mesh was
  } | null = null
  private liveWire = new THREE.MeshStandardMaterial({ color: 0x4a4a52, roughness: 0.5, metalness: 0.2 })
  private liveDots = new THREE.MeshStandardMaterial({ color: 0x8a8a92, roughness: 0.5 })
  private drag: { from: string; x: number; y: number; on: boolean; to: string | null } | null = null
  private dragLine: { line: THREE.Mesh; end: THREE.Mesh; mat: THREE.MeshBasicMaterial } | null = null
  private dragged = false // a cable was just let go: the release is no click
  private markers: THREE.Mesh[] = [] // on the floor, round what a dragged cable can go to
  // The hose of each agent, from the events machine: its rope, and its glass.
  private hoses = new Map<string, { rope: number; glass: THREE.Mesh; inner: THREE.Mesh; a: Port; b: Port }>()
  private markerTex: THREE.CanvasTexture | null = null
  private rings = new Map<string, THREE.MeshStandardMaterial>()
  private leds = new Map<string, THREE.Mesh[]>()
  private screens = new Map<string, THREE.Mesh>()
  private screenUrls = new Map<string, string | null>()
  private dies = new Map<string, { mat: THREE.MeshStandardMaterial; glow: THREE.Sprite }>()
  private hub: Thing | null = null
  private frame = { x0: -100, x1: 100, z0: -70, z1: 50 }
  private live: MapLive = { running: [], thinking: [], driving: [], busy: [] }
  private far = false
  private levels = new Map<string, number>()
  private flashes = new Map<string, number>()
  private sel: string | null = null
  private hot: string | null = null
  private hotPipe: string | null = null
  private hotWire: string | null = null
  private inset = { right: 0, bottom: 0, top: 0 }
  private insetNow = { right: 0, bottom: 0, top: 0 }
  private fly: Fly | null = null
  private raf = 0
  private last: number | null = null
  private now = 0
  private down: [number, number] | null = null
  private stopped = false
  // The map is drawn only when something changed or moves: dirty asks for
  // the next frame, and shade for its shadows too, which the camera alone
  // never changes.
  private dirty = true
  private shade = true
  private drawn = 0 // when it was last drawn
  private shaded = 0 // and its shadows
  private warm = false // its shaders are compiled: before, it is not drawn
  private ratio = Math.min(devicePixelRatio, 1.5) // pixels per point, lowered while frames come slow
  private pace = 1 / 60 // how long a frame takes, while it moves
  private slow = 0 // frames in a row that came slow
  private streak = false // the last frame was drawn too

  constructor(
    stage: HTMLElement,
    on: { select: (id: string | null) => void; items: (items: MapItem[]) => void; link?: Linker; place?: (places: MapPlace[]) => void },
  ) {
    this.stage = stage
    this.onSelect = on.select
    this.onItems = on.items
    this.linker = on.link ?? null
    this.placer = on.place ?? null
    this.canvas = document.createElement('canvas')
    this.canvas.className = 'absolute inset-0 block size-full'
    this.layer = document.createElement('div')
    // isolate: the labels' own z-index orders them among themselves only.
    this.layer.className = 'pointer-events-none absolute inset-0 isolate'
    // First, so that what the page puts over the stage stays over them.
    stage.prepend(this.canvas, this.layer)

    try {
      this.renderer = new THREE.WebGLRenderer({ canvas: this.canvas, antialias: true, alpha: true })
    } catch (err) {
      // The browser can't draw in 3D: the page says so instead of the map.
      this.canvas.remove()
      this.layer.remove()
      throw err
    }
    this.renderer.setPixelRatio(this.ratio)
    this.renderer.shadowMap.enabled = true
    this.renderer.shadowMap.type = THREE.PCFShadowMap
    this.renderer.shadowMap.autoUpdate = false // only when what casts them moves
    this.renderer.toneMapping = THREE.ACESFilmicToneMapping
    this.renderer.toneMappingExposure = 1.2
    this.labels = new CSS2DRenderer({ element: this.layer })
    this.scene.fog = new THREE.Fog(0x0b0b0d, 300, 560)
    // Only the canvas turns the view: what floats over it keeps its own clicks.
    this.controls = new OrbitControls(this.camera, this.canvas)
    this.controls.enableDamping = true
    this.controls.maxPolarAngle = 1.38
    this.controls.minDistance = 30
    this.controls.maxDistance = 520
    this.controls.addEventListener('change', () => (this.dirty = true))

    this.scene.add(new THREE.HemisphereLight(0xe6e8ee, 0x101014, 1.25))
    const key = this.key
    key.position.set(-90, 160, 110)
    key.castShadow = true
    const big = stage.clientWidth >= 700
    key.shadow.mapSize.set(big ? 2048 : 1024, big ? 2048 : 1024)
    Object.assign(key.shadow.camera, { left: -260, right: 260, top: 180, bottom: -180, near: 10, far: 600 })
    key.shadow.radius = 5
    key.shadow.bias = -0.0005
    this.scene.add(key, key.target)
    const rim = new THREE.DirectionalLight(0xdcd2c8, 0.8)
    rim.position.set(120, 60, -140)
    this.scene.add(rim)

    const floorTex = canvasTexture(256, 256, (g, w) => {
      g.fillStyle = '#121216'
      g.fillRect(0, 0, w, w)
      g.fillStyle = 'rgba(255,255,255,.18)'
      g.beginPath()
      g.arc(128, 128, 5, 0, 7)
      g.fill()
    })
    floorTex.wrapS = floorTex.wrapT = THREE.RepeatWrapping
    floorTex.repeat.set(500, 500)
    const floorGeo = new THREE.PlaneGeometry(3000, 3000)
    const floorMat = new THREE.MeshStandardMaterial({ map: floorTex, roughness: 1 })
    const floor = new THREE.Mesh(floorGeo, floorMat)
    floor.rotation.x = -Math.PI / 2
    floor.receiveShadow = true
    this.scene.add(floor)
    this.glowTex = canvasTexture(64, 64, (g) => {
      const r = g.createRadialGradient(32, 32, 0, 32, 32, 32)
      r.addColorStop(0, 'rgba(255,255,255,1)')
      r.addColorStop(0.3, 'rgba(255,255,255,.45)')
      r.addColorStop(1, 'rgba(255,255,255,0)')
      g.fillStyle = r
      g.fillRect(0, 0, 64, 64)
    })
    this.capGeo = new THREE.CapsuleGeometry(0.62, 1.7, 4, 12).rotateZ(Math.PI / 2)
    this.shared.push(floorTex, floorGeo, floorMat, this.glowTex, this.capGeo, ...Object.values(this.M))

    // The colours of the marks, from the page's own.
    const style = getComputedStyle(document.documentElement)
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!
    this.marks = Array.from({ length: 8 }, (_, i) => {
      probe.fillStyle = '#888'
      probe.fillStyle = style.getPropertyValue(`--mark-${i}`).trim() || '#888'
      probe.fillRect(0, 0, 1, 1)
      const [r, g, b] = probe.getImageData(0, 0, 1, 1).data
      return new THREE.Color(`rgb(${r},${g},${b})`)
    })
    this.fonts = Promise.all([document.fonts.load('600 54px "Inter Variable"'), document.fonts.load('400 38px "Martian Mono Variable"')]).catch(() => {})

    this.canvas.style.touchAction = 'none'
    this.canvas.addEventListener('pointermove', this.onMove)
    // First of all, before the camera's own: a press on a piece starts a cable.
    this.canvas.addEventListener('pointerdown', this.onDown, { capture: true })
    this.canvas.addEventListener('pointerup', this.onUp)
    this.resizer = new ResizeObserver(() => this.resize())
    this.resizer.observe(stage)
    this.resize()
    this.raf = requestAnimationFrame(this.loop)
  }

  dispose() {
    this.stopped = true
    cancelAnimationFrame(this.raf)
    this.resizer.disconnect()
    this.canvas.removeEventListener('pointermove', this.onMove)
    this.canvas.removeEventListener('pointerdown', this.onDown, { capture: true })
    this.canvas.removeEventListener('pointerup', this.onUp)
    this.endDrag()
    this.endShift()
    this.liveWire.dispose()
    this.liveDots.dispose()
    this.controls.dispose()
    this.clear()
    for (const x of this.shared) x.dispose()
    this.renderer.dispose()
    this.canvas.remove()
    this.layer.remove()
  }

  // ---------- what the page tells

  build(input: MapInput) {
    const again = this.world !== null
    this.clear()
    const world = new THREE.Group()
    this.world = world
    this.scene.add(world)
    const agents = new Map(input.agents.map((a) => [a.slug, a]))
    const housed = new Set(input.environments.flatMap((e) => e.homes))

    // Every other label of a row a little higher, so that they cover each
    // other less.
    const lift = (t: Thing, dy: number) => {
      t.group.children.find((o): o is CSS2DObject => o instanceof CSS2DObject)!.position.y += dy
    }

    // The middle: first the agents that work in no environment, loose on the
    // floor; then each environment, a fenced plot with who works there inside.
    // Its name is on a post at its front left corner.
    // A piece moved by hand stands where it was put, and leaves no gap; the
    // pieces the map places itself go on to the right of it, when it is in
    // their way.
    const put = (id: string): { x: number; z: number } | undefined => input.places[id]
    this.held = new Set(Object.keys(input.places))
    const taken: Box[] = []
    const plotWidth = (e: MapEnv) => Math.max(22 + (e.homes.filter((s) => agents.has(s)).length - 1) * 34 + 22, 44)
    for (const [id, p] of Object.entries(input.places)) {
      const kind = id.slice(0, id.indexOf(':')) as Kind
      const env = kind === 'env' ? input.environments.find((e) => 'env:' + e.slug === id) : undefined
      if (env) taken.push({ x0: p.x - plotWidth(env) / 2, x1: p.x + plotWidth(env) / 2, z0: p.z - 26, z1: p.z + 26 })
      else if (kind in sizes) taken.push(boxAt(kind, p.x, p.z))
    }
    // free moves a box to the right until it is clear of what was put by
    // hand, and of what the map put before it, and keeps it there.
    const free = (b: Box) => {
      let dx = 0
      const hit = (o: Box) => b.x0 + dx < o.x1 + 3 && b.x1 + dx > o.x0 - 3 && b.z0 < o.z1 + 3 && b.z1 > o.z0 - 3
      for (let i = 0; i < 400 && taken.some(hit); i++) dx += 2
      taken.push({ ...b, x0: b.x0 + dx, x1: b.x1 + dx })
      return dx
    }
    let x = 0
    let nth = 0
    const place = (a: MapAgent, ax: number, az: number) => {
      const t = this.agentThing(a, ax, az)
      if (nth++ % 2) lift(t, 9)
    }
    for (const a of input.agents.filter((a) => !housed.has(a.slug))) {
      const p = put('agent:' + a.slug)
      if (p) place(a, p.x, p.z)
      else {
        x += free(boxAt('agent', x + 17, 8))
        place(a, x + 17, 8)
        x += 34
      }
    }
    if (x > 0) x += 26
    const areas = new Map<string, Thing>()
    const plots: Plot[] = []
    const sockets = new Map<string, THREE.Vector3>() // where who may use an environment plugs in
    for (const e of input.environments) {
      const who = e.homes.map((s) => agents.get(s)).filter((a): a is MapAgent => !!a)
      // Moved, the plot goes with who works in it.
      const to = put(`env:${e.slug}`)
      if (!to) x += free({ x0: x, x1: x + plotWidth(e), z0: -28, z1: 24 })
      const x1 = x + plotWidth(e)
      const dx = to ? to.x - (x + x1) / 2 : 0
      const dz = to ? to.z - (-28 + 24) / 2 : 0
      const p = { x0: x + dx, z0: -28 + dz, x1: x1 + dx, z1: 24 + dz, item: `env:${e.slug}` }
      const env = this.plotThing(e, p)
      areas.set(e.slug, env)
      sockets.set(env.id, V(p.x0 + 9, 0, p.z0 + 4))
      who.forEach((a, i) => {
        place(a, p.x0 + 22 + i * 34, 8 + dz)
        this.homeOf.set('agent:' + a.slug, env.id)
      })
      plots.push(p)
      if (!to) x = x1 + 26
    }
    const at = (slug: string) => this.things.get('agent:' + slug)
    const placed = input.agents.map((a) => at(a.slug)!).filter(Boolean)
    // In front of each agent its events pipe goes straight to the front: the
    // map puts nothing of its own there.
    for (const t of placed) taken.push({ x0: t.pos.x - 2.5, x1: t.pos.x + 2.5, z0: t.pos.z + 12, z1: 1e4 })
    const span = placed.length ? [Math.min(...placed.map((t) => t.pos.x)), Math.max(...placed.map((t) => t.pos.x))] : [0, 0]

    // Every cable runs at right angles, around the pieces, in a lane of its
    // own where it runs along others (see route). It leaves each piece by a
    // port: an agent's motor cable from its dock in front, the cables to what
    // it has from its panel behind, side by side in the order of where they go.
    type Cable = { ids: [string, string]; a: Port; b: Port; o: { r?: number; dotted?: boolean; flows?: Flow0[] } }
    const cables: Cable[] = []
    const side = (n: number, i: number, gap = 1.2) => (i - (n - 1) / 2) * gap

    // In front of the agents, the motors, each a little to the left of the
    // agents it moves; in front of them, the plug of each provider, feeding
    // only its motors. What moves no one stands at the end of its row.
    // What has nowhere it wants to be goes after the rest, or, when nothing
    // of its row does, from where the agents start.
    const spread = <T,>(list: T[], want: (t: T) => number | null, gap: number) => {
      const known = list.map((t) => ({ t, x: want(t) })).sort((p, q) => (p.x ?? Infinity) - (q.x ?? Infinity))
      const out = new Map<T, number>()
      let last = -Infinity
      for (const k of known) {
        const px = Math.max(k.x ?? (last === -Infinity ? span[0] : last + gap), last + gap)
        out.set(k.t, px)
        last = px
      }
      return out
    }
    const mean = (xs: number[]) => (xs.length ? xs.reduce((s, v) => s + v, 0) / xs.length : null)
    const chipZ = 46
    const plugZ = 82
    const engineX = spread(
      input.engines.filter((e) => !put('engine:' + e.slug)),
      (e) => mean(input.agents.filter((a) => a.engine === e.slug).flatMap((a) => (at(a.slug) ? [at(a.slug)!.pos.x - 18] : []))),
      46,
    )
    const chips = new Map<string, Thing>()
    input.engines.forEach((e) => {
      const to = put('engine:' + e.slug)
      const ex = to ? to.x : engineX.get(e)! + free(boxAt('engine', engineX.get(e)!, chipZ))
      const chip = this.chipThing(e.slug, ex, to?.z ?? chipZ)
      chips.set(e.slug, chip)
      const moved = input.agents.filter((a) => a.engine === e.slug && at(a.slug)).sort((a, b) => at(a.slug)!.pos.x - at(b.slug)!.pos.x)
      moved.forEach((a, i) => {
        const t = at(a.slug)!
        cables.push({
          ids: [chip.id, t.id],
          a: { x: chip.pos.x + side(moved.length, i, 1.6), z: chip.pos.z - 10, out: -1 },
          b: { x: t.pos.x - 3, z: t.pos.z + dockZ, out: 1 },
          o: { r: 0.5, flows: [{ n: 3, on: 'run:' + a.slug }] },
        })
      })
    })
    const plugX = spread(
      input.providers.filter((p) => !put('provider:' + p)),
      (p) => mean(input.engines.filter((e) => e.provider === p).map((e) => chips.get(e.slug)!.pos.x)),
      52,
    )
    input.providers.forEach((p) => {
      const to = put('provider:' + p)
      const px = to ? to.x : plugX.get(p)! + free(boxAt('provider', plugX.get(p)!, plugZ))
      const plug = this.plugThing(p, px, to?.z ?? plugZ)
      const fed = input.engines.filter((e) => e.provider === p).sort((a, b) => chips.get(a.slug)!.pos.x - chips.get(b.slug)!.pos.x)
      fed.forEach((e, i) => {
        const c = chips.get(e.slug)!
        cables.push({
          ids: [plug.id, c.id],
          a: { x: plug.pos.x + side(fed.length, i, 2), z: plug.pos.z - 7, out: -1 },
          b: { x: c.pos.x, z: c.pos.z + 10, out: 1 },
          o: { r: 0.7, flows: [{ n: 3, on: 'think:' + e.slug }] },
        })
      })
    })

    // Behind, the browsers and the memories, each wired to the agents that
    // have it, in lines no wider than the agents.
    const back = -74
    const lineGap = 50
    type Item = { id: string; w: number; dz: number; make: (x: number, z: number) => Thing; to: { agent: string; flows: Flow0[] }[] }
    const row: Item[] = []
    const everyone = (all: boolean, some: string[]) => input.agents.filter((a) => all || some.includes(a.slug)).map((a) => ({ agent: a.slug }))
    for (const b of input.browsers)
      row.push({ id: 'browser:' + b.slug, w: 28, dz: 0, make: (bx, bz) => this.monitorThing(b.slug, bx, bz), to: everyone(b.all, b.agents).map((t) => ({ ...t, flows: [{ n: 2, on: `drive:${b.slug}:${t.agent}` }] })) })
    for (const m of input.memories)
      row.push({
        id: 'memory:' + m.folder,
        w: 21,
        dz: 8,
        make: (mx, mz) => this.memThing(m, mx, mz),
        to: m.plugged.map((agent) => ({
          agent,
          flows: [
            { n: 1, on: 'run:' + agent },
            { n: 1, on: 'run:' + agent, back: true, off: 0.5 },
          ],
        })),
      })
    const gap = 30
    const widest = Math.max(380, span[1] - span[0] + 140)
    const lines: Item[][] = [[]]
    let used = 0
    for (const r of row.filter((r) => !put(r.id))) {
      if (used > 0 && used + gap + r.w > widest) {
        lines.push([])
        used = 0
      }
      lines[lines.length - 1].push(r)
      used += (used > 0 ? gap : 0) + r.w
    }
    const backItems: { t: Thing; to: Item['to'] }[] = []
    // Every other label of the row a little higher, wherever its piece
    // stands, so that it stays as it was when the piece is held there.
    const nthBack = new Map(row.map((r, i) => [r.id, i]))
    const make = (r: Item, x: number, z: number) => {
      const t = r.make(x, z)
      if (nthBack.get(r.id)! % 2) lift(t, 18)
      backItems.push({ t, to: r.to })
    }
    lines.forEach((line, n) => {
      const z = back - n * lineGap
      const total = line.reduce((s, r) => s + r.w, 0) + gap * (line.length - 1)
      let rx = (span[0] + span[1]) / 2 - total / 2
      line.forEach((r) => {
        rx += free(boxAt(r.id.startsWith('memory:') ? 'memory' : 'browser', rx + r.w / 2, z + r.dz))
        make(r, rx + r.w / 2, z + r.dz)
        rx += r.w + gap
      })
    })
    for (const r of row) {
      const to = put(r.id)
      if (to) make(r, to.x, to.z)
    }
    const front = (t: Thing) => t.pos.z + (t.kind === 'memory' ? 3.2 : 3.6)
    const leaving = new Map<string, number>() // cables that leave each agent backwards
    const plan: { a: Thing; t: Thing; flows: Flow0[] }[] = []
    for (const b of backItems)
      for (const link of b.to) {
        const a = at(link.agent)
        if (!a) continue
        plan.push({ a, t: b.t, flows: link.flows })
      }
    // The environments an agent may use without working there: dotted, to
    // the back of its server.
    const usable: { a: Thing; env: Thing; e: MapEnv; agent: string }[] = []
    for (const e of input.environments)
      for (const ag of input.agents) {
        if (e.homes.includes(ag.slug) || !(e.all || e.agents.includes(ag.slug))) continue
        const a = at(ag.slug)
        if (a) usable.push({ a, env: areas.get(e.slug)!, e, agent: ag.slug })
      }
    for (const p of [...plan.map((p) => p.a), ...usable.map((u) => u.a)]) leaving.set(p.id, (leaving.get(p.id) ?? 0) + 1)
    for (const [id, n] of leaving) this.panel(this.things.get(id)!, n)
    const arriving = new Map<string, number>()
    for (const t of [...plan.map((p) => p.t), ...usable.map((u) => u.env)]) arriving.set(t.id, (arriving.get(t.id) ?? 0) + 1)
    for (const [id, at] of sockets) this.socket(this.things.get(id)!, at, arriving.get(id) ?? 0)
    // An agent's cables leave its panel side by side, in the order of where
    // they go; and come into what they go to in the order of where they
    // come from, so that they cross as little as they can.
    const backs = [
      ...plan.map((p) => ({ a: p.a, t: p.t, env: null as MapEnv | null, agent: '', flows: p.flows })),
      ...usable.map((u) => ({ a: u.a, t: u.env, env: u.e, agent: u.agent, flows: [] as Flow0[] })),
    ]
    const toX = (t: Thing) => sockets.get(t.id)?.x ?? t.pos.x
    const slots = (key: (b: (typeof backs)[number]) => string, order: (b: (typeof backs)[number]) => number) => {
      const out = new Map<(typeof backs)[number], number>()
      const groups = new Map<string, (typeof backs)[number][]>()
      for (const b of backs) groups.set(key(b), [...(groups.get(key(b)) ?? []), b])
      for (const list of groups.values()) list.sort((p, q) => order(p) - order(q)).forEach((b, i) => out.set(b, side(list.length, i)))
      return out
    }
    const outs = slots(
      (b) => b.a.id,
      (b) => toX(b.t),
    )
    const ins = slots(
      (b) => b.t.id,
      (b) => b.a.pos.x,
    )
    for (const b of backs) {
      const a: Port = { x: b.a.pos.x + outs.get(b)!, z: b.a.pos.z + backZ, out: -1 }
      const ix = toX(b.t) + ins.get(b)!
      if (b.env)
        cables.push({
          ids: [b.a.id, b.t.id],
          a,
          b: { x: ix, z: sockets.get(b.t.id)!.z - 1, out: -1 },
          o: { dotted: true, flows: [{ n: 2, on: `busy:${b.env.slug}:${b.agent}` }] },
        })
      else cables.push({ ids: [b.a.id, b.t.id], a, b: { x: ix, z: front(b.t), out: 1 }, o: { r: 0.34, flows: b.flows } })
    }

    // In front of all, the events machine: every event comes into it, and it
    // sends each down the hose of every agent it is for; and what an agent
    // sends comes back up its hose. A hose leaves each agent's mouth and goes
    // into a mouth of its own at the machine's back, in the order of the
    // agents, so that they cross little.
    const those = [...this.things.values()]
    const order = [...placed].sort((p, q) => p.pos.x - q.pos.x)
    const hubW = Math.max(26, order.length * 4.4 + 10)
    const hubAt = put('hub:events')
    const hubX = hubAt?.x ?? (Math.min(...those.map((t) => t.pos.x)) + Math.max(...those.map((t) => t.pos.x))) / 2
    const hubZ = hubAt?.z ?? Math.max(...those.map((t) => t.pos.z)) + 42
    const mouths = order.map((_, i) => hubX + side(order.length, i, 4.4))
    const hub = this.hubThing(hubX, hubZ, hubW, mouths.map((m) => m - hubX))
    for (const t of placed) {
      hub.links.add(t.id)
      t.links.add(hub.id)
    }

    // Each piece is in the way of every cable but its own, which leave it by
    // its ports; and the plots of the environments are a little in the way of
    // the cables that pass through them.
    this.boxes = [...this.things.values()].map((t) => ({ id: t.id, box: boxAt(t.kind, t.group.position.x, t.group.position.z) }))
    this.boxes.find((b) => b.id === hub.id)!.box = { x0: hubX - hubW / 2, x1: hubX + hubW / 2, z0: hubZ - hubDepth / 2 - 0.6, z1: hubZ + hubDepth / 2 }
    for (const [id, at] of sockets) {
      const w = ((arriving.get(id) ?? 0) * 1.2 + 1.6) / 2
      if (arriving.get(id)) this.boxes.push({ id, box: { x0: at.x - w, x1: at.x + w, z0: at.z - 1, z1: at.z + 1 } })
    }
    this.plotBoxes = plots.map((p) => ({ id: p.item, box: { x0: p.x0, x1: p.x1, z0: p.z0, z1: p.z1 } }))
    const paths = route(
      cables.map((c) => ({ a: c.a, b: c.b })),
      this.boxes.map((b) => b.box),
      plots,
    )
    // The hoses find their way as the cables do, in lanes a hose wide.
    const hoseLegs = order.map((t, i) => ({ a: { x: t.pos.x, z: t.pos.z + dockZ, out: 1 as const }, b: { x: mouths[i], z: hubZ - hubDepth / 2, out: -1 as const } }))
    const hoseRoutes = route(
      hoseLegs,
      this.boxes.map((b) => b.box),
      [],
      3.2,
    ).map((pts) => pts.map((p) => V(p.x, 0, p.z)))

    // Each cable is a rope with weight, laid along its path, that falls and
    // lies on the floor without passing through another.
    const ropes = new Ropes(
      {
        wire: new THREE.Color(0x4a4a52),
        wireHi: new THREE.Color(0xc4c4cc),
        bead: new THREE.Color(0x8a8a92),
        beadHi: new THREE.Color(0xe0e0e6),
      },
      this.lay,
    )
    this.ropes = ropes
    // Where two cables cross, the later is laid over the earlier: at that
    // point it rises by the other's thickness.
    const radius = (c: Cable) => (c.o.dotted ? 0.45 : (c.o.r ?? 0.42))
    const routes = paths.map((pts) => pts.map((p) => V(p.x, 0, p.z)))
    this.plots(plots, [...routes.map((pts, k) => ({ pts, r: radius(cables[k]) })), ...hoseRoutes.map((pts) => ({ pts, r: 1.2 }))])
    // The hoses are laid first, and the cables over them where they cross;
    // where two cross, the later goes over the earlier.
    const all = [...hoseRoutes.map((pts) => ({ pts, r: 1.25 })), ...routes.map((pts, k) => ({ pts, r: radius(cables[k]) }))]
    const segments = all.map(({ pts }) => pts.slice(1).map((b, i) => ({ a: pts[i], b })))
    const humps = all.map(() => [] as { x: number; z: number; h: number }[])
    for (let j = 0; j < all.length; j++)
      for (let i = 0; i < j; i++)
        for (const s1 of segments[j])
          for (const s2 of segments[i]) {
            const hit = crossing(s1.a, s1.b, s2.a, s2.b)
            if (hit) humps[j].push({ x: hit.x, z: hit.z, h: all[i].r * 2 + 0.05 })
          }
    hoseRoutes.forEach((pts, k) => {
      const rope = ropes.add(`hose:${order[k].key}`, this.ortho(pts, 0.5, 4), { radius: 1.25, dotted: false, hidden: true, ends: [3.2, 2.4], humps: humps[k] })
      this.hoses.set(order[k].key, { rope, glass: new THREE.Mesh(), inner: new THREE.Mesh(), ...hoseLegs[k] })
    })
    cables.forEach((c, k) => {
      const rope = ropes.add(`wire:${c.ids[0]}|${c.ids[1]}`, this.ortho(routes[k]), { radius: radius(c), dotted: !!c.o.dotted, humps: humps[hoseRoutes.length + k] })
      this.wire(c.ids, rope, c.o, { a: c.a, b: c.b, r: radius(c), dotted: !!c.o.dotted })
    })
    ropes.finish({ wire: this.M.rope, bead: this.M.rope })
    world.add(ropes.group)
    if (import.meta.env.DEV) Object.assign(window, { __ropes: ropes, __map: this }) // to look closely in checks
    // Each hose is the glass of the events' pipe, drawn round its rope.
    for (const [slug, h] of this.hoses) {
      h.glass = new THREE.Mesh(this.hoseGeo(h.rope, 1.25), this.M.glass)
      h.glass.renderOrder = 2
      h.glass.userData.pipe = slug
      h.inner = new THREE.Mesh(this.hoseGeo(h.rope, 1.2), this.M.inner)
      world.add(h.glass, h.inner)
      this.pipes.push(h.glass)
    }

    const xs = [...this.things.values()].map((t) => t.pos.x)
    const zs = [...this.things.values()].map((t) => t.pos.z)
    const bx0 = Math.min(...xs) - 26
    const bx1 = Math.max(...xs) + 26
    this.frame = { x0: bx0, x1: bx1, z0: Math.min(-40, ...zs) - 10, z1: Math.max(...zs) + 14 }
    // The sun follows the floor, and its shadows cover all of it.
    const cx = (bx0 + bx1) / 2
    this.key.target.position.set(cx, 0, 0)
    this.key.position.set(cx - 90, 160, 110)
    const half = (bx1 - bx0) / 2 + 40
    Object.assign(this.key.shadow.camera, { left: -half, right: half, top: 240, bottom: -240 })
    this.key.shadow.camera.updateProjectionMatrix()

    for (const t of this.things.values()) for (const l of t.links) this.things.get(l)?.links.add(t.id)
    for (const [slug, url] of this.screenUrls) this.setScreen(slug, url)
    this.onItems([...this.things.values()].map((t) => ({ id: t.id, kind: t.kind, key: t.key, el: t.el, links: [...t.links] })))
    if (!again) {
      this.home()
      const s = this.sel && (this.sel.startsWith('pipe:') || this.sel.startsWith('wire:') || this.things.has(this.sel) ? this.sel : null)
      if (s) this.select(s)
    }
    this.paint()
    this.invalidate()
    // The shaders are compiled first, off the frames where they would stall
    // it; only then is it drawn, and its cables fall.
    if (!this.warm) {
      const done = () => {
        if (this.world !== world || this.warm) return
        this.warm = true
        this.invalidate()
      }
      this.renderer.compileAsync(this.scene, this.camera).then(done, done)
      setTimeout(done, 4000)
    }
  }

  // invalidate asks for the map to be drawn again, with its shadows.
  private invalidate() {
    this.dirty = this.shade = true
  }

  setLive(live: MapLive) {
    this.live = live
    this.invalidate()
  }

  // setScreens tells each agent's monitor what to show.
  setScreens(screens: Record<string, AgentScreen>) {
    this.invalidate()
    this.screenData = screens
    for (const s of this.screensOf) this.drawScreen(s.slug, s.tex)
  }

  // select lights a thing and what it is wired to, and flies to it, unless
  // move is false. A pipe is "pipe:<agent>", and the main one "pipe:*".
  select(id: string | null, move = true) {
    this.invalidate()
    this.sel = id
    this.paint()
    if (!id || !move) return
    if (id.startsWith('pipe:')) {
      const a = this.things.get('agent:' + id.slice(5))
      const h = this.hub
      if (a && h) this.flyTo(a.pos.clone().lerp(h.pos, 0.5), this.tall() ? 330 : 220)
      else if (h) this.flyTo(h.pos.clone().setY(8), this.tall() ? 260 : 170)
      return
    }
    const w = this.wires.find((x) => x.id === id)
    if (w) return this.flyTo(this.ropes!.path(w.rope).getPointAt(0.5).setY(0), this.tall() ? 260 : 170)
    const t = this.things.get(id)
    if (t) this.flyTo(t.pos.clone().setY(t.kind === 'agent' ? 16 : 12), (t.kind === 'agent' ? 230 : 170) * (this.tall() ? 1.5 : 1))
  }

  // setQuiet hides the labels, but for what is hovered, chosen, wired to what
  // is chosen, or where a dragged cable can go.
  setQuiet(quiet: boolean) {
    this.layer.toggleAttribute('data-quiet', quiet)
  }

  // setInset keeps the middle of the view clear of what covers the stage: a
  // sheet on the right, or one from the bottom.
  setInset(right: number, bottom: number, top = 0) {
    this.inset = { right, bottom, top }
    this.dirty = true
  }

  // setScreen shows a picture of a browser's page on its monitor; null, a
  // closed browser.
  setScreen(slug: string, url: string | null) {
    this.screenUrls.set(slug, url)
    const screen = this.screens.get(slug)
    if (!screen) return
    const mat = screen.material as THREE.MeshBasicMaterial
    if (!url) {
      if (mat.userData.url !== null) {
        mat.map?.dispose()
        mat.map = this.closedScreen()
        mat.userData.url = null
        mat.needsUpdate = true
        this.dirty = true
      }
      return
    }
    new THREE.TextureLoader().load(url, (tex) => {
      if (this.stopped || this.screens.get(slug) !== screen) return tex.dispose()
      tex.colorSpace = THREE.SRGBColorSpace
      tex.anisotropy = 8
      mat.map?.dispose()
      mat.map = tex
      mat.userData.url = url
      mat.needsUpdate = true
      this.dirty = true
    })
  }

  // shoot sends an event down an agent's hose, from the events machine into
  // it, or out of it up to the machine, along the hose as it lies now.
  shoot(way: 'in' | 'out', agent: string, delay = 0) {
    const h = this.hoses.get(agent)
    if (!h || !this.world || !this.ropes) return
    const pts = this.ropes.points(h.rope, 2)
    const path = new THREE.CurvePath<THREE.Vector3>()
    path.add(new THREE.CatmullRomCurve3(way === 'in' ? pts.reverse() : pts))
    const mesh = new THREE.Mesh(this.capGeo, way === 'in' ? this.M.light : this.M.lightOut)
    mesh.scale.setScalar(1.25)
    mesh.visible = false
    this.glow(mesh, 8, way === 'in' ? 0.9 : 0.4, undefined, false)
    this.world.add(mesh)
    // where it arrives flashes: the agent, or the events machine
    this.shots.push({ mesh, path, t0: this.now + delay, d: 0.6 + path.getLength() / 60, into: way === 'in' ? agent : '*' })
    this.dirty = true
  }

  // home shows the whole floor.
  home() {
    const f = this.frame
    const cx = (f.x0 + f.x1) / 2
    const cz = (f.z0 + f.z1) / 2 - 4
    const w = f.x1 - f.x0 + 10
    const aspect = Math.max(0.3, this.camera.aspect)
    const tan = 2 * Math.tan(THREE.MathUtils.degToRad(this.camera.fov / 2))
    this.fly = null
    this.controls.target.set(cx, 0, cz)
    let d: number
    if (this.tall()) {
      // On a phone the floor is seen from its side, so that its long way,
      // from the provider to the last environment, runs down the screen.
      d = Math.max((1.12 * (f.z1 - f.z0 + 24)) / aspect, 0.8 * w) / tan
      this.camera.position.set(cx + d * 0.52, d * 0.86, cz + d * 0.04)
    } else {
      d = (1.22 * Math.max(w / aspect, (f.z1 - f.z0) * 1.1)) / tan
      this.camera.position.set(cx - d * 0.04, d * 0.86, cz + d * 0.52)
    }
    this.controls.maxDistance = Math.max(520, d * 1.4)
    const fog = this.scene.fog as THREE.Fog
    fog.near = Math.max(300, d * 0.9)
    fog.far = fog.near + 260 + d * 0.4
    this.controls.update()
    this.dirty = true
  }

  private tall() {
    return this.camera.aspect < 0.8
  }

  // ---------- the things

  private keep<T extends { dispose(): void }>(x: T): T {
    this.trash.push(x)
    return x
  }

  private clear() {
    if (this.world) {
      this.scene.remove(this.world)
      for (const s of this.shots) (s.mesh.children[0] as THREE.Sprite | undefined)?.material.dispose()
    }
    for (const t of this.things.values()) t.wrap.remove()
    for (const x of this.trash) x.dispose()
    for (const s of this.screens.values()) (s.material as THREE.MeshBasicMaterial).map?.dispose()
    this.trash = []
    this.world = null
    this.things = new Map()
    this.wires = []
    // Drawn again, the cables lie where they lay.
    if (this.ropes) this.lay = this.ropes.layout()
    this.ropes?.dispose()
    this.ropes = null
    this.flows = []
    this.pipes = []
    this.shots = []
    this.motions = []
    this.screensOf = []
    this.hoses = new Map()
    this.homeOf = new Map()
    this.rings = new Map()
    this.leds = new Map()
    this.screens = new Map()
    this.dies = new Map()
    this.hub = null
  }

  private mesh(geo: THREE.BufferGeometry, mat: THREE.Material, x: number, y: number, z: number, parent: THREE.Object3D, o: { shadow?: boolean; edges?: boolean } = {}) {
    const m = new THREE.Mesh(this.keep(geo), mat)
    m.position.set(x, y, z)
    m.castShadow = o.shadow !== false
    m.receiveShadow = true
    if (o.edges) m.add(new THREE.LineSegments(this.keep(new THREE.EdgesGeometry(geo, 30)), this.M.edge))
    parent.add(m)
    return m
  }

  // glow is a soft light around a thing. A passing one (kept false) is let go
  // of by whoever made it.
  private glow(parent: THREE.Object3D, size: number, opacity: number, pos?: THREE.Vector3, kept = true) {
    const mat = new THREE.SpriteMaterial({ map: this.glowTex, blending: THREE.AdditiveBlending, depthWrite: false, transparent: true, opacity })
    if (kept) this.keep(mat)
    const s = new THREE.Sprite(mat)
    s.scale.set(size, size, 1)
    if (pos) s.position.copy(pos)
    parent.add(s)
    return s
  }

  private rbox(w: number, h: number, d: number, r = 0.6) {
    return new RoundedBoxGeometry(w, h, d, 3, Math.min(r, w / 2 - 0.01, h / 2 - 0.01, d / 2 - 0.01))
  }

  private extrude(shape: THREE.Shape, depth: number, bevel = 0.25) {
    const g = new THREE.ExtrudeGeometry(shape, { depth, bevelEnabled: bevel > 0, bevelThickness: bevel, bevelSize: bevel, bevelSegments: 3, curveSegments: 24 })
    g.translate(0, 0, -depth / 2)
    return g
  }

  private group(x: number, z: number) {
    const g = new THREE.Group()
    g.position.set(x, 0, z)
    this.world!.add(g)
    return g
  }

  private thing(kind: Kind, key: string, group: THREE.Group, labelAt: THREE.Vector3) {
    const id = `${kind}:${key}`
    group.traverse((o) => {
      if ((o as THREE.Mesh).isMesh) o.userData.item = id
    })
    const wrap = document.createElement('div')
    const el = document.createElement('div')
    el.className = labelClass
    el.dataset.item = id
    wrap.append(el)
    el.addEventListener('click', (e) => {
      e.stopPropagation()
      if (!this.dragged) this.onSelect(id)
    })
    // Pressed and dragged, the label moves its piece; its dot, at its right,
    // shown while the piece is under the pointer, starts a cable.
    el.addEventListener('pointerdown', (e) => {
      e.stopPropagation()
      this.startShift(id, e)
    })
    if (kind !== 'hub' && this.linker) {
      const dot = document.createElement('span')
      dot.className =
        'absolute top-1/2 -right-2.5 size-4 -translate-y-1/2 cursor-crosshair rounded-full border-[3px] border-ink-1 bg-paper opacity-0 shadow-md transition-opacity group-hover/lb:opacity-100 group-data-[hot]/lb:opacity-100 max-md:hidden'
      dot.title = t('Drag to connect')
      dot.addEventListener('pointerdown', (e) => {
        e.stopPropagation()
        this.startDrag(id, e)
      })
      el.append(dot)
    }
    el.addEventListener('pointerenter', () => this.hover(id))
    el.addEventListener('pointerleave', () => this.hover(null))
    const label = new CSS2DObject(wrap)
    label.position.copy(labelAt)
    group.add(label)
    const made: Thing = { id, kind, key, group, pos: group.position.clone(), wrap, el, links: new Set() }
    this.things.set(id, made)
    return made
  }

  // An agent: its mark, the four modules or its photo, on a plinth.
  private agentThing(a: MapAgent, x: number, z: number) {
    const g = this.group(x, z)
    const ring = this.keep(new THREE.MeshStandardMaterial({ color: 0xa4a4ae, roughness: 0.28, metalness: 0.85, emissive: 0xffffff, emissiveIntensity: 0 }))
    this.rings.set(a.slug, ring)
    const face = new THREE.Group()
    this.markFace(a, face)
    this.blockBody(a, g, face, ring)
    if (a.engine) this.port(g, -3, 0.5, dockZ, 1, 0.5)
    return this.thing('agent', a.slug, g, V(0, 26, 0))
  }

  // drawScreen draws an agent's screen: whether it works and on what, as its
  // turn line says, and the events it got and sent, with how long ago.
  private drawScreen(slug: string, tex: THREE.CanvasTexture) {
    const d = this.screenData[slug] ?? { on: false, alert: false, word: '', detail: '', feed: [] }
    const g = (tex.image as HTMLCanvasElement).getContext('2d')!
    const w = 512
    const h = 320
    const fit = (text: string, max: number) => {
      if (g.measureText(text).width <= max) return text
      let s = text
      while (s && g.measureText(s + '…').width > max) s = s.slice(0, -1)
      return s + '…'
    }
    g.fillStyle = '#0b0b0e'
    g.fillRect(0, 0, w, h)
    g.beginPath()
    g.arc(36, 40, 9, 0, 7)
    if (d.on || d.alert) {
      g.fillStyle = d.alert ? tijolo : '#ffffff'
      g.fill()
    } else {
      g.lineWidth = 3
      g.strokeStyle = '#6c6c74'
      g.stroke()
    }
    g.fillStyle = d.alert ? tijolo : d.on ? '#ffffff' : '#9a9aa2'
    g.font = '600 30px "Inter Variable", system-ui, sans-serif'
    g.fillText(fit(d.word, w - 80), 58, 51)
    g.font = '400 22px "Inter Variable", system-ui, sans-serif'
    g.fillStyle = '#9a9aa2'
    g.fillText(fit(d.detail, w - 48), 24, 90)
    g.fillStyle = '#26262c'
    g.fillRect(24, 110, w - 48, 2)
    g.font = '400 21px "Martian Mono Variable", ui-monospace, monospace'
    if (!d.feed.length) {
      g.fillStyle = '#6c6c74'
      g.fillText(t('no events'), 24, 152)
    }
    d.feed.slice(0, 4).forEach((e, i) => {
      const y = 152 + i * 42
      g.fillStyle = e.way === 'in' ? '#e9e9ee' : '#7a7a82'
      g.textAlign = 'right'
      g.fillText(e.ago, w - 24, y)
      const room = w - 48 - g.measureText(e.ago).width - 24
      g.textAlign = 'left'
      g.fillText(fit(`${e.way === 'in' ? '↓' : '↑'} ${e.type}`, room), 24, y)
    })
    g.textAlign = 'left'
    tex.needsUpdate = true
    this.dirty = true
  }

  // An agent: a block, square and on the floor, made like a machine. Its mark lies on its top, in a frame; its front is its screen,
  // with the mouth of the events' pipe below it in a bolted flange, a row of
  // lights and its name plate; its sides breathe through vents; its cables go
  // out of its back. While it works its mark's pieces rise and fall like
  // keys, its lights run, its vents and the groove round its top glow, and a
  // light runs round its top. A failed turn lights its last light, and its
  // screen, in the colour of what stops.
  private blockBody(a: MapAgent, g: THREE.Group, face: THREE.Group, status: THREE.Material) {
    const W = 18
    const H = 15.5
    const half = W / 2
    const foot = 0.9
    const bh = H - foot
    const mid = foot + bh / 2
    // its plinth, and the block on it
    this.mesh(this.rbox(W + 2.4, foot, W + 2.4, 0.3), this.M.body, 0, foot / 2, 0, g)
    this.mesh(this.rbox(W, bh, W, 1.2), this.M.body2, 0, mid, 0, g, { edges: true })
    // steel guards on its four upright edges
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) this.mesh(this.rbox(1.7, bh - 0.3, 1.7, 0.4), this.M.steel, sx * (half - 0.5), mid, sz * (half - 0.5), g)
    // the groove of light round its top, and a seam near its foot
    for (const [x, z, long] of [
      [0, half + 0.02, true],
      [0, -half - 0.02, true],
      [half + 0.02, 0, false],
      [-half - 0.02, 0, false],
    ] as const) {
      this.mesh(new THREE.BoxGeometry(long ? W - 3.6 : 0.12, 0.28, long ? 0.12 : W - 3.6), status, x, H - 0.9, z, g, { shadow: false })
      this.mesh(new THREE.BoxGeometry(long ? W - 3.6 : 0.12, 0.2, long ? 0.12 : W - 3.6), this.M.dark, x, foot + 0.9, z, g, { shadow: false })
    }
    // vents on its sides, lit from inside while it works
    const vent = this.keep(new THREE.MeshStandardMaterial({ color: 0x2c2c33, roughness: 0.5, metalness: 0.3, emissive: 0xffffff, emissiveIntensity: 0 }))
    for (const sx of [-1, 1]) {
      this.mesh(this.rbox(0.2, 6.8, 11.4, 0.1), this.M.dark, sx * (half + 0.02), 8.6, 0, g, { shadow: false })
      for (let k = 0; k < 7; k++) this.mesh(this.rbox(0.45, 0.42, 10.6, 0.1), vent, sx * (half + 0.16), 5.8 + k * 0.92, 0, g, { shadow: false })
    }
    // its front: the screen in a steel frame
    this.mesh(this.rbox(15, 9.6, 0.5, 0.5), this.M.steel, 0, 10.1, half + 0.12, g)
    this.mesh(this.rbox(14.2, 8.8, 0.3, 0.4), this.M.dark, 0, 10.1, half + 0.3, g, { shadow: false })
    const tex = this.keep(canvasTexture(512, 320, () => {}))
    const screen = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(13.4, 8.2)), this.keep(new THREE.MeshBasicMaterial({ map: tex, toneMapped: false })))
    screen.position.set(0, 10.1, half + 0.47)
    g.add(screen)
    this.screensOf.push({ slug: a.slug, tex })
    this.drawScreen(a.slug, tex)
    // below it, the mouth of the events' pipe, in a bolted flange
    this.mesh(this.rbox(4.8, 4.8, 0.6, 0.35), this.M.steel, 0, 3.2, half + 0.25, g)
    for (const bx of [-1.75, 1.75]) for (const by of [-1.75, 1.75]) this.mesh(new THREE.CylinderGeometry(0.28, 0.28, 0.3, 10).rotateX(Math.PI / 2), this.M.body, bx, 3.2 + by, half + 0.6, g, { shadow: false })
    this.mesh(new THREE.CircleGeometry(1.32, 28), this.M.dark, 0, 3.2, half + 0.56, g, { shadow: false })
    this.collar(V(0, 3.2, (half + 0.55 + dockZ) / 2).add(g.position), V(0, 0, 1), 1.27, 1.7, dockZ - half - 0.55)
    // a row of lights at its left, its last one for a failed turn
    const lights = [0, 1, 2, 3, 4].map((i) => {
      const m = new THREE.Mesh(this.keep(new THREE.BoxGeometry(0.75, 0.75, 0.25)), this.keep(new THREE.MeshBasicMaterial({ color: 0x2a2a30 })))
      m.position.set(-7.3 + i * 1.05, 3.2, half + 0.13)
      g.add(m)
      return m.material as THREE.MeshBasicMaterial
    })
    // and its name plate at its right
    const plate = this.keep(
      canvasTexture(256, 80, (c, w, h) => {
        c.fillStyle = '#1c1c21'
        c.fillRect(0, 0, w, h)
        c.strokeStyle = '#3a3a42'
        c.lineWidth = 4
        c.strokeRect(2, 2, w - 4, h - 4)
        c.fillStyle = '#b4b4bc'
        c.font = '500 34px "Martian Mono Variable", ui-monospace, monospace'
        c.textAlign = 'center'
        c.textBaseline = 'middle'
        let name = a.slug.toUpperCase()
        while (name.length > 3 && c.measureText(name).width > w - 24) name = name.slice(0, -1)
        c.fillText(name, w / 2, h / 2 + 2)
      }),
    )
    const tag = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(4.8, 1.5)), this.keep(new THREE.MeshBasicMaterial({ map: plate })))
    tag.position.set(5, 3.2, half + 0.03)
    g.add(tag)
    // the step in front, where the motor's cable plugs in
    this.mesh(this.rbox(8, 1.2, dockZ - half + 0.6, 0.3), this.M.body, -3, 0.6, (half + dockZ) / 2 - 0.3, g)
    // its mark, lying on its top in a frame, bolted at its corners
    for (const [x, z, long] of [
      [0, 8.1, true],
      [0, -8.1, true],
      [8.1, 0, false],
      [-8.1, 0, false],
    ] as const)
      this.mesh(this.rbox(long ? 16.6 : 0.6, 0.5, long ? 0.6 : 16.6, 0.2), this.M.steel, x, H + 0.15, z, g)
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) this.mesh(new THREE.CylinderGeometry(0.35, 0.35, 0.3, 10), this.M.body, sx * 8.1, H + 0.45, sz * 8.1, g, { shadow: false })
    face.rotation.x = -Math.PI / 2
    face.scale.setScalar(0.86)
    face.position.set(0, H + 0.2, 0)
    g.add(face)
    const keys = face.children.filter((c, i) => i > 0 && (c as THREE.Mesh).isMesh && c.position.z > 0.5 && !(c as THREE.Mesh).geometry.type.startsWith('Plane'))
    const rest = keys.map((k) => k.position.z)
    // the light that runs round its top
    const runner = new THREE.Mesh(this.keep(new THREE.SphereGeometry(0.38, 12, 8)), this.M.light)
    g.add(runner)
    const halo = this.glow(runner, 5, 0)
    const edge = (u: number) => {
      const e = half - 1.6
      const k = (u % 1) * 4
      const f = k % 1
      const p = [
        [-e + 2 * e * f, e],
        [e, e - 2 * e * f],
        [e - 2 * e * f, -e],
        [-e, -e + 2 * e * f],
      ][Math.floor(k)]
      return V(p[0], H + 0.55, p[1])
    }
    const dim = new THREE.Color(0x2a2a30)
    const white = new THREE.Color(0xffffff)
    const red = new THREE.Color(tijolo)
    this.motions.push((t, _dt, level) => {
      const l = level('run:' + a.slug)
      keys.forEach((k, i) => (k.position.z = rest[i] + Math.max(0, Math.sin(t * 5 - i * 1.6)) * 1.1 * l))
      runner.position.copy(edge(t * 0.22))
      runner.visible = l > 0.03
      halo.material.opacity = 0.9 * l
      vent.emissiveIntensity = 0.18 * l * (0.75 + 0.25 * Math.sin(t * 3))
      lights.forEach((m, i) => {
        if (i === 4) return void m.color.copy(this.screenData[a.slug]?.alert ? red : dim)
        m.color.copy(dim).lerp(white, l * (Math.sin(t * 7 - i * 0.9) > 0.3 ? 1 : 0.12))
      })
    })
  }

  // markFace is an agent's mark, on both sides of a plate: its photo, or
  // its modules in its colour.
  private markFace(a: MapAgent, face: THREE.Group) {
    const s = 0.72
    const col = this.marks[a.color % 8]
    const plate = new THREE.Mesh(this.keep(this.extrude(roundRect(-12, -12, 24, 24, 6.24), 1.6, 0.35)), this.M.body2)
    plate.scale.setScalar(s)
    plate.castShadow = true
    face.add(plate)
    if (a.photo) {
      const img = this.keep(canvasTexture(256, 256, () => {}))
      const im = new Image()
      im.onload = () => {
        const c = (img.image as HTMLCanvasElement).getContext('2d')!
        c.save()
        c.beginPath()
        c.roundRect(0, 0, 256, 256, 66)
        c.clip()
        const k = Math.max(256 / im.width, 256 / im.height)
        c.drawImage(im, (256 - im.width * k) / 2, (256 - im.height * k) / 2, im.width * k, im.height * k)
        c.restore()
        img.needsUpdate = true
        this.dirty = true
      }
      im.src = a.photo
      const mat = this.keep(new THREE.MeshBasicMaterial({ map: img, transparent: true }))
      for (const side of [1, -1]) {
        const p = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(23.4 * s, 23.4 * s)), mat)
        p.position.z = side * (1.16 * s + 0.2)
        if (side < 0) p.rotation.y = Math.PI
        face.add(p)
      }
    } else {
      plate.material = this.keep(new THREE.MeshStandardMaterial({ color: col.clone().lerp(new THREE.Color(0x0b0b0d), 0.85), roughness: 0.45, metalness: 0.2 }))
      const mod = this.keep(new THREE.MeshStandardMaterial({ color: col, roughness: 0.38, metalness: 0.15 }))
      cells(a.seed).forEach((k, i) => {
        if (k === 7) return
        const ox = -10 + (i % 2) * 10
        const oy = 10 - (i > 1 ? 10 : 0)
        let sh: THREE.Shape
        if (k === 5) sh = roundRect(ox, oy - 10, 10, 10, 0.01)
        else if (k === 4 || k === 6) {
          sh = new THREE.Shape()
          sh.absarc(ox + 5, oy - 5, k === 4 ? 4.4 : 2.4, 0, Math.PI * 2, false)
        } else {
          // A quarter disc, by its corner: the corner and the angle it starts at.
          const [cx, cy, a0] = (
            [
              [ox, oy, -Math.PI / 2],
              [ox + 10, oy, Math.PI],
              [ox + 10, oy - 10, Math.PI / 2],
              [ox, oy - 10, 0],
            ] as const
          )[k]
          sh = new THREE.Shape()
          sh.moveTo(cx, cy)
          sh.lineTo(cx + 10 * Math.cos(a0), cy + 10 * Math.sin(a0))
          sh.absarc(cx, cy, 10, a0, a0 + Math.PI / 2, false)
          sh.lineTo(cx, cy)
        }
        const geo = this.keep(this.extrude(sh, 1.4, 0.18))
        for (const side of [1, -1]) {
          const m = new THREE.Mesh(geo, mod)
          m.scale.setScalar(s)
          m.position.z = side * 1.5 * s
          m.castShadow = true
          face.add(m)
        }
      })
    }
  }

  // port is where a cable plugs into a thing: a steel sleeve on its face,
  // the way the cable goes (way 1 out of the front, -1 out of the back).
  private port(g: THREE.Group, x: number, y: number, z: number, way: number, r: number) {
    this.mesh(new THREE.CylinderGeometry(r * 1.4, r * 1.55, 1, 14).rotateX((way * Math.PI) / 2), this.M.steel, x, y, z + way * 0.5, g)
  }

  // Behind an agent, its panel, with a port for each cable that goes out of it
  // to what it has.
  private panel(t: Thing, n: number) {
    this.mesh(this.rbox(n * 1.2 + 2.2, 1.8, 1.8, 0.4), this.M.body2, 0, 0.9, backZ + 0.9, t.group, { edges: true })
    for (let i = 0; i < n; i++) this.port(t.group, (i - (n - 1) / 2) * 1.2, 0.42, backZ, -1, 0.42)
    for (const o of t.group.children) if ((o as THREE.Mesh).isMesh) o.userData.item = t.id
  }

  // Motor: the chip of the Cpu icon. Its die lights while it thinks.
  private chipThing(slug: string, x: number, z: number) {
    const g = this.group(x, z)
    this.mesh(this.rbox(15, 2.6, 15, 0.9), this.M.body, 0, 2.4, 0, g, { edges: true })
    for (let side = 0; side < 4; side++)
      for (const k of [-4.5, 0, 4.5]) {
        const pin = new THREE.Group()
        pin.rotation.y = (side * Math.PI) / 2
        g.add(pin)
        this.mesh(new THREE.BoxGeometry(1.1, 0.5, 3), this.M.steel, k, 2.2, 8.6, pin)
        this.mesh(new THREE.BoxGeometry(1.1, 2.2, 0.5), this.M.steel, k, 1.1, 9.9, pin)
      }
    const mat = this.keep(new THREE.MeshStandardMaterial({ color: 0x1a1a1e, emissive: 0xffffff, emissiveIntensity: 0.25, roughness: 0.3 }))
    this.mesh(this.rbox(7.4, 1, 7.4, 0.4), mat, 0, 4.1, 0, g)
    this.dies.set(slug, { mat, glow: this.glow(g, 22, 0.25, V(0, 5.4, 0)) })
    return this.thing('engine', slug, g, V(0, 13, 0))
  }

  // Provider: the plug of the Plug icon, prongs up; its cord runs to the motor.
  private plugThing(slug: string, x: number, z: number) {
    const g = this.group(x, z)
    const s = 0.9
    const b = new THREE.Shape()
    b.moveTo(7, -8)
    b.lineTo(17, -8)
    b.quadraticCurveTo(18, -8, 18, -9)
    b.lineTo(18, -13)
    b.absarc(14, -13, 4, 0, -Math.PI / 2, true)
    b.lineTo(10, -17)
    b.absarc(10, -13, 4, -Math.PI / 2, -Math.PI, true)
    b.lineTo(6, -9)
    b.quadraticCurveTo(6, -8, 7, -8)
    const body = this.mesh(this.extrude(b, 7, 0.5), this.M.body2, 0, 0, 0, g)
    body.scale.setScalar(s)
    body.position.set(-12 * s, 19 * s, 0)
    for (const px of [9, 15]) this.mesh(this.rbox(1.5, 5.8, 1.5, 0.5), this.M.steel, (px - 12) * s, (19 - 5) * s, 0, g)
    this.mesh(new THREE.CylinderGeometry(1.1, 1.4, 2.4, 20), this.M.body, 0, (19 - 17) * s - 0.2, 0, g)
    this.mesh(new THREE.CylinderGeometry(5, 5.6, 1, 40), this.M.body, 0, 0.5, 0, g)
    return this.thing('provider', slug, g, V(0, 23, 0))
  }

  // Memory: the card of the MemoryStick icon, standing in its slot, its
  // contacts lit while it is plugged.
  private memThing(m: MapMemory, x: number, z: number) {
    const g = this.group(x, z)
    this.mesh(this.rbox(20, 2.2, 5.5, 0.6), this.M.body, 0, 1.1, 0, g, { edges: true })
    this.mesh(new THREE.BoxGeometry(18, 0.2, 1.6), this.M.dark, 0, 2.22, 0, g, { shadow: false })
    const card = new THREE.Group()
    card.position.y = 1.2
    g.add(card)
    this.mesh(this.rbox(18, 9, 1.1, 0.9), this.M.body2, 0, 6.5, 0, card, { edges: true })
    const contact = new THREE.BoxGeometry(1.1, 1.6, 1.25)
    this.keep(contact)
    for (let k = 0; k < 9; k++) {
      const c = new THREE.Mesh(contact, m.plugged ? this.M.paper : this.M.off)
      c.position.set(-7.2 + k * 1.8, 1.4, 0)
      card.add(c)
    }
    for (const sx of [-9.2, 9.2]) this.mesh(new THREE.BoxGeometry(1.2, 1.4, 1.3), this.M.dark, sx, 6.8, 0, card, { shadow: false })
    const draw = (c: CanvasRenderingContext2D, w: number, h: number) => {
      c.clearRect(0, 0, w, h)
      c.fillStyle = '#26262c'
      c.beginPath()
      c.roundRect(0, 0, w, h, 30)
      c.fill()
      c.fillStyle = 'rgba(255,255,255,.12)'
      c.beginPath()
      c.roundRect(28, 28, 72, 72, 18)
      c.fill()
      c.strokeStyle = '#d1d1d6'
      c.lineWidth = 2.5
      c.lineCap = 'round'
      c.lineJoin = 'round'
      c.save()
      c.translate(40, 40)
      c.scale(2, 2)
      for (const p of ['M2 6h20v10H2z', 'M8 12v-2', 'M12 12v-2', 'M16 12v-2']) c.stroke(new Path2D(p))
      c.restore()
      c.fillStyle = '#f5f5f7'
      c.font = '600 54px "Inter Variable", system-ui, sans-serif'
      c.fillText(m.name, 120, 82, w - 140)
      c.fillStyle = '#8e8e93'
      c.font = '400 30px "Inter Variable", system-ui, sans-serif'
      c.fillText(t('In the prompt'), 32, 160, 170)
      c.fillText(t('Files'), 210, 160, 150)
      c.fillText(t('Changed'), 370, 160, 130)
      c.fillStyle = '#f5f5f7'
      c.font = '400 38px "Martian Mono Variable", ui-monospace, monospace'
      c.fillText('~' + m.tokens, 32, 210, 170)
      c.fillText(String(m.files), 210, 210, 150)
      c.fillText(m.updated || '—', 370, 210, 130)
    }
    const face = this.keep(canvasTexture(512, 256, draw))
    this.fonts.then(() => {
      draw((face.image as HTMLCanvasElement).getContext('2d')!, 512, 256)
      face.needsUpdate = true
      this.dirty = true
    })
    const mat = this.keep(new THREE.MeshBasicMaterial({ map: face, transparent: true }))
    for (const side of [1, -1]) {
      const f = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(16.6, 8.3)), mat)
      f.position.set(0, 6.6, side * 0.58)
      if (side < 0) f.rotation.y = Math.PI
      card.add(f)
    }
    return this.thing('memory', m.folder, g, V(0, 17, 0))
  }

  // Environment: its plot. At its front left corner, a post with its name and
  // a lamp, on while it is on and blinking while a command runs there; the
  // plot itself is drawn after the cables, which its fence lets through.
  private plotThing(e: MapEnv, p: Plot) {
    const g = this.group(p.x0 + 4, p.z1 - 4)
    this.mesh(new THREE.CylinderGeometry(0.22, 0.3, 5, 12), this.M.steel, 0, 2.5, 0, g)
    const lamp = new THREE.Mesh(this.keep(new THREE.SphereGeometry(0.6, 16, 10)), e.enabled ? this.M.light : this.M.off)
    lamp.position.y = 5.5
    g.add(lamp)
    if (e.enabled) this.glow(lamp, 6, 0.75)
    this.leds.set(e.slug, e.enabled ? [lamp] : [])
    const t = this.thing('env', e.slug, g, V(0, 6.5, 0))
    t.el.classList.add('translate-x-1/2') // from the corner on
    t.pos.set((p.x0 + p.x1) / 2, 0, (p.z0 + p.z1) / 2)
    return t
  }

  // At the back of a plot, a low socket where the cables of the
  // agents that may use it, without working there, plug in.
  private socket(t: Thing, at: THREE.Vector3, n: number) {
    if (!n) return
    const w = n * 1.2 + 1.6
    const x = at.x - t.group.position.x
    const z = at.z - t.group.position.z
    this.mesh(this.rbox(w, 1.3, 2, 0.35), this.M.body2, x, 0.65, z, t.group, { edges: true })
    for (let i = 0; i < n; i++) this.port(t.group, x + (i - (n - 1) / 2) * 1.2, 0.45, z - 1, -1, 0.45)
    for (const o of t.group.children) if ((o as THREE.Mesh).isMesh) o.userData.item = t.id
  }

  // Browser: a monitor, with the page open in it.
  private monitorThing(slug: string, x: number, z: number) {
    const g = this.group(x, z)
    this.mesh(this.rbox(10, 0.9, 6, 0.4), this.M.body, 0, 0.45, 0, g)
    this.mesh(this.rbox(1.6, 7, 1.2, 0.5), this.M.body, 0, 4, -0.6, g)
    this.mesh(this.rbox(27, 17.6, 1.3, 0.9), this.M.body2, 0, 15.6, 0, g, { edges: true })
    const mat = this.keep(new THREE.MeshBasicMaterial({ map: this.closedScreen() }))
    mat.userData.url = null
    const screen = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(25.4, 15.9)), mat)
    screen.position.set(0, 15.6, 0.67)
    g.add(screen)
    this.screens.set(slug, screen)
    return this.thing('browser', slug, g, V(0, 27, 0))
  }

  private closedScreen() {
    return canvasTexture(512, 320, (c, w, h) => {
      c.fillStyle = '#0e0e11'
      c.fillRect(0, 0, w, h)
      c.fillStyle = '#5a5a62'
      c.font = '500 30px "Inter Variable", system-ui, sans-serif'
      c.textAlign = 'center'
      c.fillText(t('closed'), w / 2, h / 2 + 10)
    })
  }

  // The plots of the environments: gravel, fenced, the fence open where a
  // cable or an agent's pipe passes over the edge.
  private plots(plots: Plot[], routes: { pts: THREE.Vector3[]; r: number }[]) {
    // What passes over a plot's edge: the cables, and each agent's pipe.
    const passing = routes.flatMap(({ pts, r }) => pts.slice(1).map((b, i) => ({ a: pts[i], b, r: r + 1.2 })))
    for (const p of plots) {
      this.gravel(p)
      this.fence(p, passing)
    }
  }

  // runs are the stretches of a plot's edge that nothing passes over.
  private runs(loop: THREE.Vector2[], passing: { a: THREE.Vector3; b: THREE.Vector3; r: number }[]) {
    const near = (q: THREE.Vector2) =>
      passing.some(({ a, b, r }) => {
        const dx = b.x - a.x
        const dz = b.z - a.z
        const u = Math.max(0, Math.min(1, ((q.x - a.x) * dx + (q.y - a.z) * dz) / (dx * dx + dz * dz || 1)))
        return Math.hypot(a.x + dx * u - q.x, a.z + dz * u - q.y) < r
      })
    const blocked = loop.map(near)
    const first = blocked.indexOf(true)
    if (first < 0) return { runs: [[...loop, loop[0]]], closed: true }
    const runs: THREE.Vector2[][] = []
    let cur: THREE.Vector2[] = []
    for (let k = 1; k <= loop.length; k++) {
      const i = (first + k) % loop.length
      if (blocked[i]) {
        if (cur.length) runs.push(cur)
        cur = []
      } else cur.push(loop[i])
    }
    if (cur.length) runs.push(cur)
    return { runs: runs.filter((r) => r.length * 0.25 > 2), closed: false }
  }

  // A fence round a plot: posts and two rails, open where something passes,
  // with taller posts at each side of the opening.
  private fence(p: Plot, passing: { a: THREE.Vector3; b: THREE.Vector3; r: number }[]) {
    const { runs, closed } = this.runs(outline(p), passing)
    const geos: THREE.BufferGeometry[] = []
    for (const run of runs) {
      const len = (run.length - 1) * 0.25
      const n = Math.max(1, Math.round(len / 3.6))
      for (let k = 0; k <= n; k++) {
        if (closed && k === n) break
        const q = run[Math.round(((run.length - 1) * k) / n)]
        const gate = !closed && (k === 0 || k === n)
        const h = gate ? 3.2 : 2.3
        geos.push(new THREE.BoxGeometry(gate ? 0.6 : 0.42, h, gate ? 0.6 : 0.42).translate(q.x, h / 2, q.y))
        if (gate) geos.push(new THREE.SphereGeometry(0.5, 14, 10).translate(q.x, h + 0.3, q.y))
      }
      const pts = run.filter((_, i) => i % 3 === 0 || i === run.length - 1)
      for (const ry of [1.0, 1.95]) {
        const curve = new THREE.CatmullRomCurve3(
          pts.map((q) => V(q.x, ry, q.y)),
          closed,
        )
        geos.push(new THREE.TubeGeometry(curve, Math.max(4, Math.ceil(len / 0.6)), 0.11, 6, closed))
      }
    }
    if (!geos.length) return
    const m = new THREE.Mesh(this.keep(mergeGeometries(geos)), this.keep(new THREE.MeshStandardMaterial({ color: 0x8a8a94, roughness: 0.32, metalness: 0.8 })))
    geos.forEach((g) => g.dispose())
    m.castShadow = true
    m.receiveShadow = true
    m.userData.item = p.item
    m.userData.floor = true // a press on it turns the view
    this.world!.add(m)
  }

  private speckles(base: string, n: number, light: number) {
    const tex = canvasTexture(256, 256, (g, w, h) => {
      g.fillStyle = base
      g.fillRect(0, 0, w, h)
      let seed = 7
      const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647)
      for (let i = 0; i < n; i++) {
        const v = Math.round(20 + rnd() * light)
        g.fillStyle = `rgb(${v},${v},${v + 4})`
        g.beginPath()
        g.arc(rnd() * w, rnd() * h, 0.8 + rnd() * 2.4, 0, 7)
        g.fill()
      }
    })
    tex.wrapS = tex.wrapT = THREE.RepeatWrapping
    tex.anisotropy = 8
    return this.keep(tex)
  }

  // The ground of a fenced plot: fine gravel, on the floor.
  private gravel(p: Plot) {
    const w = p.x1 - p.x0
    const h = p.z1 - p.z0
    const px = 4
    const alpha = this.keep(
      canvasTexture(Math.round(w * px), Math.round(h * px), (g, cw, ch) => {
        g.fillStyle = '#fff'
        g.beginPath()
        g.roundRect(0, 0, cw, ch, plotCorner * px)
        g.fill()
      }),
    )
    const map = this.speckles('#1a1a1f', 2600, 44)
    map.repeat.set(w / 9, h / 9)
    const mat = this.keep(new THREE.MeshStandardMaterial({ map, alphaMap: alpha, transparent: true, depthWrite: false, roughness: 1 }))
    const m = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(w, h)), mat)
    m.rotation.x = -Math.PI / 2
    m.position.set((p.x0 + p.x1) / 2, 0.03, (p.z0 + p.z1) / 2)
    m.receiveShadow = true
    m.userData.item = p.item
    m.userData.floor = true // a press on it turns the view
    this.world!.add(m)
  }

  // ortho is a cable through points joined at right angles, its corners
  // rounded.
  private ortho(points: THREE.Vector3[], y = 0.5, round = 2.2) {
    const pts = points.map((p) => p.clone().setY(y)).filter((p, i, l) => i === 0 || p.distanceTo(l[i - 1]) > 0.01)
    const path = new THREE.CurvePath<THREE.Vector3>()
    let from = pts[0]
    for (let i = 1; i < pts.length - 1; i++) {
      const at = pts[i]
      const inLen = at.distanceTo(pts[i - 1])
      const outLen = at.distanceTo(pts[i + 1])
      const r = Math.min(round, inLen / 2, outLen / 2)
      const a = at.clone().add(pts[i - 1].clone().sub(at).normalize().multiplyScalar(r))
      const b = at.clone().add(pts[i + 1].clone().sub(at).normalize().multiplyScalar(r))
      if (from.distanceTo(a) > 0.01) path.add(new THREE.LineCurve3(from, a))
      if (r > 0.01) path.add(new THREE.QuadraticBezierCurve3(a, at, b))
      from = b
    }
    path.add(new THREE.LineCurve3(from, pts[pts.length - 1]))
    return path
  }

  // A soft wire is drawn only while one of its ends is chosen: what every
  // agent has would otherwise cover the floor.
  private wire(ids: [string, string], rope: number, o: { flows?: Flow0[] }, how: { a: Port; b: Port; r: number; dotted: boolean }): Wire {
    const id = `wire:${ids[0]}|${ids[1]}`
    const wire = { id, ids, rope, ...how }
    this.wires.push(wire)
    const curve = this.ropes!.path(rope)
    this.things.get(ids[0])?.links.add(ids[1])
    this.things.get(ids[1])?.links.add(ids[0])
    const dot = this.keep(new THREE.SphereGeometry(0.5, 12, 8))
    for (const f of o.flows ?? [])
      for (let i = 0; i < f.n; i++) {
        const m = new THREE.Mesh(dot, f.back ? this.M.lightOut : this.M.light)
        m.visible = false
        this.glow(m, 4.4, f.back ? 0.45 : 0.85)
        this.world!.add(m)
        this.flows.push({ mesh: m, curve, len: curve.getLength(), u: i / f.n + (f.off ?? 0), back: !!f.back, on: f.on, ids, soft: false })
      }
    return wire
  }

  // hoseGeo is the glass of a hose round its rope, as it lies now: given the
  // one it has, moved there.
  private hoseGeo(rope: number, r: number, geo?: THREE.BufferGeometry) {
    return tube(this.ropes!.points(rope, 2), r, 14, geo)
  }

  // redrawHoses follows the ropes of the hoses while they move.
  private redrawHoses() {
    for (const h of this.hoses.values()) {
      h.glass.geometry = this.hoseGeo(h.rope, 1.25, h.glass.geometry)
      h.inner.geometry = this.hoseGeo(h.rope, 1.2, h.inner.geometry)
    }
  }

  // The events machine: a long block like the agents', in front of them, its
  // screen with the latest events of all of Nexus on its front, a mouth for
  // each agent's hose at its back, and a groove of light round its top that
  // flashes as an event goes through.
  private hubThing(x: number, z: number, W: number, mouths: number[]) {
    const g = this.group(x, z)
    const D = hubDepth
    const H = 12
    const foot = 0.9
    const bh = H - foot
    this.mesh(this.rbox(W + 2.4, foot, D + 2.4, 0.3), this.M.body, 0, foot / 2, 0, g)
    this.mesh(this.rbox(W, bh, D, 1.2), this.M.body2, 0, foot + bh / 2, 0, g, { edges: true })
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) this.mesh(this.rbox(1.7, bh - 0.3, 1.7, 0.4), this.M.steel, sx * (W / 2 - 0.5), foot + bh / 2, sz * (D / 2 - 0.5), g)
    const groove = this.keep(new THREE.MeshStandardMaterial({ color: 0xa4a4ae, roughness: 0.28, metalness: 0.85, emissive: 0xffffff, emissiveIntensity: 0 }))
    this.rings.set('*', groove)
    for (const [gx, gz, long] of [
      [0, D / 2 + 0.02, true],
      [0, -D / 2 - 0.02, true],
      [W / 2 + 0.02, 0, false],
      [-W / 2 - 0.02, 0, false],
    ] as const)
      this.mesh(new THREE.BoxGeometry(long ? W - 3.6 : 0.12, 0.28, long ? 0.12 : D - 3.6), groove, gx, H - 0.9, gz, g, { shadow: false })
    // its screen
    this.mesh(this.rbox(15, 9.4, 0.5, 0.5), this.M.steel, 0, 6.4, D / 2 + 0.12, g)
    this.mesh(this.rbox(14.2, 8.6, 0.3, 0.4), this.M.dark, 0, 6.4, D / 2 + 0.3, g, { shadow: false })
    const tex = this.keep(canvasTexture(512, 320, () => {}))
    const screen = new THREE.Mesh(this.keep(new THREE.PlaneGeometry(13.4, 8.2)), this.keep(new THREE.MeshBasicMaterial({ map: tex, toneMapped: false })))
    screen.position.set(0, 6.4, D / 2 + 0.47)
    g.add(screen)
    this.screensOf.push({ slug: '*', tex })
    this.drawScreen('*', tex)
    // vents along its front, either side of the screen
    for (const sx of [-1, 1])
      if (W > 26) for (let k = 0; k < 6; k++) this.mesh(this.rbox((W - 22) / 2 - 2, 0.42, 0.45, 0.1), this.M.dark, sx * (W / 4 + 5.5), 3.6 + k * 0.92, D / 2 + 0.16, g, { shadow: false })
    // a mouth for each hose at its back, in a bolted flange
    for (const mx of mouths) {
      this.mesh(this.rbox(3.6, 3.6, 0.5, 0.3), this.M.steel, mx, 2.4, -D / 2 - 0.2, g)
      this.mesh(new THREE.CircleGeometry(1.32, 24), this.M.dark, mx, 2.4, -D / 2 - 0.46, g, { shadow: false }).rotation.y = Math.PI
      this.collar(V(mx, 2.4, -D / 2 - 0.9).add(g.position), V(0, 0, 1), 1.27, 1.65, 1.2)
    }
    const t = this.thing('hub', 'events', g, V(0, 19, 0))
    this.hub = t
    return t
  }

  // collar is a short hollow ring along dir: inner and outer radius, and how deep.
  private collar(p: THREE.Vector3, dir: THREE.Vector3, inner: number, outer: number, depth: number) {
    const h = depth / 2
    const profile = [V(inner, -h), V(outer, -h), V(outer, h), V(inner, h), V(inner, -h)].map((v) => new THREE.Vector2(v.x, v.y))
    const ring = this.mesh(new THREE.LatheGeometry(profile, 40), this.M.steel, p.x, p.y, p.z, this.world!)
    ring.quaternion.setFromUnitVectors(V(0, 1, 0), dir.clone().normalize())
    return ring
  }

  // ---------- hover, choose

  private related(id: string) {
    const s = this.sel
    if (!s || id === s) return true
    if (s === 'pipe:*') return id.startsWith('agent:')
    if (s.startsWith('wire:')) return s.slice(5).split('|').includes(id)
    if (s.startsWith('pipe:')) return id === 'agent:' + s.slice(5)
    return !!this.things.get(s)?.links.has(id)
  }

  private paint() {
    this.dirty = true
    for (const t of this.things.values()) {
      t.el.toggleAttribute('data-sel', t.id === this.sel)
      t.el.toggleAttribute('data-hot', t.id === this.hot && t.id !== this.sel)
      t.el.toggleAttribute('data-dim', !this.related(t.id))
      t.el.toggleAttribute('data-lit', !!this.sel && t.id !== this.sel && this.related(t.id))
    }
    const lit = new Set(this.wires.filter((w) => (!!this.sel && (w.ids.includes(this.sel) || this.sel === w.id)) || this.hotWire === w.id).map((w) => w.id))
    this.ropes?.paint((id) => lit.has(id))
    for (const p of this.pipes) {
      const a = p.userData.pipe as string
      p.material = this.sel === 'pipe:' + a || this.hotPipe === a ? this.M.glassHi : this.M.glass
    }
  }

  private hover(id: string | null) {
    this.hot = id
    this.canvas.style.cursor = id ? 'grab' : this.hotPipe || this.hotWire ? 'pointer' : ''
    this.paint()
  }

  private pick(e: PointerEvent): { item?: string; floor?: boolean; pipe?: string; wire?: string } {
    if (!this.world) return {}
    const r = this.canvas.getBoundingClientRect()
    const p = new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1)
    this.ray.setFromCamera(p, this.camera)
    for (const h of this.ray.intersectObject(this.world, true)) {
      if (h.object === this.ropes?.picker && h.instanceId !== undefined) {
        const wire = this.ropes.idOf(h.instanceId)
        if (wire) return { wire }
        continue
      }
      const u = h.object.userData
      if (u.item) return { item: u.item as string, floor: !!u.floor }
      if (u.pipe) return { pipe: u.pipe as string }
      if (u.wire) return { wire: u.wire as string }
    }
    return {}
  }

  private onMove = (e: PointerEvent) => {
    if (e.buttons || e.pointerType === 'touch') return
    const p = this.pick(e)
    this.hotPipe = p.pipe ?? null
    this.hotWire = p.wire ?? null
    this.hover(p.item ?? null)
  }

  private onDown = (e: PointerEvent) => {
    this.down = [e.clientX, e.clientY]
    this.fly = null
    if (e.pointerType !== 'mouse' || e.button !== 0) return
    // A press on a piece takes it, to move it; but not on the floor of an
    // environment, where, as on the rest of the floor, one turns the view.
    const p = this.pick(e)
    if (p.item && !p.floor) this.startShift(p.item, e)
  }

  private onUp = (e: PointerEvent) => {
    const d = this.down
    this.down = null
    if (!d || this.dragged || Math.hypot(e.clientX - d[0], e.clientY - d[1]) > 6) return
    const p = this.pick(e)
    this.onSelect(p.item ?? (p.pipe ? 'pipe:' + p.pipe : (p.wire ?? null)))
  }

  // ---------- connecting, by dragging a cable from one piece to another

  private startDrag(from: string, e: PointerEvent) {
    if (!this.linker || e.pointerType !== 'mouse' || e.button !== 0) return
    this.endDrag()
    this.drag = { from, x: e.clientX, y: e.clientY, on: false, to: null }
    this.controls.enabled = false
    window.addEventListener('pointermove', this.onDragMove)
    window.addEventListener('pointerup', this.onDragUp)
  }

  private onDragMove = (e: PointerEvent) => {
    const d = this.drag
    const from = d && this.things.get(d.from)
    if (!d || !from || !this.world) return
    if (!d.on) {
      if (Math.hypot(e.clientX - d.x, e.clientY - d.y) < 6) return
      d.on = true
      const mat = new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.55, depthTest: false })
      const line = new THREE.Mesh(new THREE.CylinderGeometry(0.5, 0.5, 1, 12), mat)
      const end = new THREE.Mesh(new THREE.SphereGeometry(1.1, 16, 10), mat)
      for (const m of [line, end]) {
        m.renderOrder = 9
        m.raycast = () => {}
        this.world.add(m)
      }
      this.dragLine = { line, end, mat }
      this.layer.toggleAttribute('data-linking', true)
      this.showTargets(d.from)
    }
    // Where the pointer is on the floor, and what is under it that the cable
    // can go to.
    const r = this.canvas.getBoundingClientRect()
    this.ray.setFromCamera(new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1), this.camera)
    const at = this.ray.ray.intersectPlane(new THREE.Plane(new THREE.Vector3(0, 1, 0), -1), new THREE.Vector3())
    const under = (document.elementFromPoint(e.clientX, e.clientY)?.closest('[data-item]') as HTMLElement | null)?.dataset.item ?? this.pick(e).item ?? null
    d.to = under && under !== d.from && this.linker!.can(d.from, under) ? under : null
    this.hover(d.to)
    this.canvas.style.cursor = d.to ? 'copy' : 'grabbing'
    const a = from.pos.clone().setY(from.kind === 'agent' ? 3 : 1.5)
    const b = d.to ? this.things.get(d.to)!.pos.clone().setY(1.5) : (at ?? a)
    const { line, end, mat } = this.dragLine!
    const len = Math.max(0.01, a.distanceTo(b))
    line.position.copy(a).lerp(b, 0.5)
    line.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), b.clone().sub(a).normalize())
    line.scale.set(1, len, 1)
    end.position.copy(b)
    mat.opacity = d.to ? 0.9 : 0.45
  }

  private onDragUp = () => {
    const d = this.drag
    this.endDrag()
    if (!d?.on) return
    // What the release would choose is no choice: it ended a cable.
    this.dragged = true
    setTimeout(() => (this.dragged = false), 0)
    if (d.to) this.linker?.drop(d.from, d.to)
  }

  private endDrag() {
    window.removeEventListener('pointermove', this.onDragMove)
    window.removeEventListener('pointerup', this.onDragUp)
    this.controls.enabled = true
    this.drag = null
    if (this.dragLine) {
      for (const m of [this.dragLine.line, this.dragLine.end]) {
        m.removeFromParent()
        m.geometry.dispose()
      }
      this.dragLine.mat.dispose()
      this.dragLine = null
    }
    this.clearTargets()
    this.layer.toggleAttribute('data-linking', false)
    this.hover(null)
  }

  // showTargets marks what a cable dragged from a piece can go to: its label,
  // and a frame of light round it on the floor; the rest fades.
  private showTargets(from: string) {
    if (!this.world || !this.linker) return
    this.markerTex ??= (() => {
      const tex = canvasTexture(256, 256, (c, w, h) => {
        c.fillStyle = 'rgba(255,255,255,.07)'
        c.strokeStyle = '#ffffff'
        c.lineWidth = 9
        c.beginPath()
        c.roundRect(8, 8, w - 16, h - 16, 42)
        c.fill()
        c.stroke()
      })
      this.shared.push(tex)
      return tex
    })()
    let n = 0
    for (const [id, t] of this.things) {
      if (id === from || !this.linker.can(from, id)) continue
      n++
      t.el.toggleAttribute('data-target', true)
      const b = (id.startsWith('env:') ? this.plotBoxes : this.boxes).find((x) => x.id === id)?.box
      if (!b) continue
      const m = new THREE.Mesh(
        new THREE.PlaneGeometry(b.x1 - b.x0 + 5, b.z1 - b.z0 + 5).rotateX(-Math.PI / 2),
        new THREE.MeshBasicMaterial({ map: this.markerTex, transparent: true, depthWrite: false, opacity: 0.8 }),
      )
      m.position.set((b.x0 + b.x1) / 2, 0.35, (b.z0 + b.z1) / 2)
      m.renderOrder = 8
      m.raycast = () => {}
      this.world.add(m)
      this.markers.push(m)
    }
    this.linker.dragging?.({ from, targets: n })
  }

  private clearTargets() {
    if (this.markers.length || this.layer.hasAttribute('data-linking')) this.linker?.dragging?.(null)
    for (const t of this.things.values()) t.el.toggleAttribute('data-target', false)
    for (const m of this.markers) {
      m.removeFromParent()
      m.geometry.dispose()
      ;(m.material as THREE.Material).dispose()
    }
    this.markers = []
  }

  // ---------- moving pieces: pressed and dragged, a piece goes with the
  // pointer, its cables drawn straight to where they go; let go, it stays
  // there, and its cables and hose find their way again.

  // where the pointer is on the floor
  private floorAt(e: PointerEvent) {
    const r = this.canvas.getBoundingClientRect()
    this.ray.setFromCamera(new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1), this.camera)
    return this.ray.ray.intersectPlane(new THREE.Plane(new THREE.Vector3(0, 1, 0), 0), new THREE.Vector3())
  }

  private startShift(item: string, e: PointerEvent) {
    if (!this.placer || e.pointerType !== 'mouse' || e.button !== 0 || !this.world) return
    // An agent that works in an environment moves with its plot.
    const id = this.homeOf.get(item) ?? item
    const box = (id.startsWith('env:') ? this.plotBoxes : this.boxes).find((b) => b.id === id)?.box
    const at = this.floorAt(e)
    if (!box || !at) return
    this.endShift()
    this.endDrag()
    // What goes with it: the piece; a plot, with its floor, its fence, and
    // who works in it.
    const t = this.things.get(id)
    const objs: THREE.Object3D[] = t ? [t.group] : []
    const moved = new Set([id])
    if (id.startsWith('env:')) {
      for (const o of this.world.children) if (o.userData.item === id && !objs.includes(o)) objs.push(o)
      for (const [a, env] of this.homeOf)
        if (env === id) {
          objs.push(this.things.get(a)!.group)
          moved.add(a)
        }
    }
    const grab = new THREE.Vector2((box.x0 + box.x1) / 2 - at.x, (box.z0 + box.z1) / 2 - at.z)
    this.shift = { id, box, grab, x: e.clientX, y: e.clientY, on: false, to: null, ghost: null, objs, from: objs.map((o) => o.position.clone()), moved, live: [], hidden: { ropes: [], meshes: [] }, at: 0, red: new Map() }
    this.controls.enabled = false
    window.addEventListener('pointermove', this.onShiftMove)
    window.addEventListener('pointerup', this.onShiftUp)
  }

  private onShiftMove = (e: PointerEvent) => {
    const m = this.shift
    const at = this.floorAt(e)
    if (!m || !at || !this.world) return
    if (!m.on) {
      if (Math.hypot(e.clientX - m.x, e.clientY - m.y) < 6) return
      m.on = true
      const w = m.box.x1 - m.box.x0
      const h = m.box.z1 - m.box.z0
      m.ghost = new THREE.Mesh(new THREE.PlaneGeometry(w + 2, h + 2).rotateX(-Math.PI / 2), new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0.12, depthWrite: false }))
      m.ghost.renderOrder = 9
      m.ghost.raycast = () => {}
      this.world.add(m.ghost)
      // Its cables and hoses are drawn where they would run, the real ones
      // hidden till it is let go.
      for (const w of this.wires) {
        const am = m.moved.has(w.ids[0])
        const bm = m.moved.has(w.ids[1])
        if (!am && !bm) continue
        const mesh = new THREE.Mesh(new THREE.BufferGeometry(), w.dotted ? this.liveDots : this.liveWire)
        mesh.castShadow = true
        mesh.raycast = () => {}
        this.world.add(mesh)
        m.live.push({ a: w.a, b: w.b, am, bm, r: w.dotted ? 0.3 : w.r, hose: false, mesh })
        m.hidden.ropes.push(w.rope)
      }
      for (const [slug, h] of this.hoses) {
        const am = m.moved.has('agent:' + slug)
        const bm = m.moved.has('hub:events')
        if (!am && !bm) continue
        const mesh = new THREE.Mesh(new THREE.BufferGeometry(), this.M.glass)
        mesh.renderOrder = 2
        const inner = new THREE.Mesh(new THREE.BufferGeometry(), this.M.inner)
        for (const x of [mesh, inner]) {
          x.raycast = () => {}
          this.world.add(x)
        }
        m.live.push({ a: h.a, b: h.b, am, bm, r: 1.25, hose: true, mesh, inner })
        m.hidden.meshes.push(h.glass, h.inner)
      }
      for (const k of m.hidden.ropes) this.ropes?.off(k, true)
      for (const x of m.hidden.meshes) x.visible = false
      this.canvas.style.cursor = 'grabbing'
      this.hover(null)
    }
    // Its middle where the pointer took it, on whole units.
    const cx = Math.round(at.x + m.grab.x)
    const cz = Math.round(at.z + m.grab.y)
    const dx = cx - (m.box.x0 + m.box.x1) / 2
    const dz = cz - (m.box.z0 + m.box.z1) / 2
    m.objs.forEach((o, i) => o.position.set(m.from[i].x + dx, m.from[i].y, m.from[i].z + dz))
    const hx = (m.box.x1 - m.box.x0) / 2
    const hz = (m.box.z1 - m.box.z0) / 2
    const b = { x0: cx - hx, x1: cx + hx, z0: cz - hz, z1: cz + hz }
    // It may not stand on another piece, nor anything but an environment on
    // a plot, where only who works there stands.
    const hit = (o: Box) => b.x0 < o.x1 && b.x1 > o.x0 && b.z0 < o.z1 && b.z1 > o.z0
    const env = m.id.startsWith('env:')
    const mine = (id: string) => id === m.id || (env && this.homeOf.get(id) === m.id)
    const ok = !this.boxes.some((o) => !mine(o.id) && hit(o.box)) && !this.plotBoxes.some((o) => o.id !== m.id && hit(o.box))
    m.to = ok ? new THREE.Vector2(cx, cz) : null
    m.ghost!.position.set(cx, 0.25, cz)
    const g = m.ghost!.material as THREE.MeshBasicMaterial
    g.color.set(ok ? 0xffffff : tijolo)
    g.opacity = ok ? 0.12 : 0.3
    this.redden(m, !ok)
    // A few times a second, its cables find their way from where it is now.
    if (performance.now() - m.at > 60) {
      m.at = performance.now()
      this.drawLive(m, dx, dz)
    }
  }

  // drawLive draws where the cables and hoses of a piece being moved would
  // run, were it let go where it is now.
  private drawLive(m: NonNullable<typeof this.shift>, dx: number, dz: number) {
    if (!m.live.length) return
    const at = (p: Port, moves: boolean): Port => (moves ? { x: p.x + dx, z: p.z + dz, out: p.out } : p)
    const legs = m.live.map((l) => ({ a: at(l.a, l.am), b: at(l.b, l.bm) }))
    // Only the pieces near them are in their way, so that it is quick.
    const xs = legs.flatMap((l) => [l.a.x, l.b.x])
    const zs = legs.flatMap((l) => [l.a.z, l.b.z])
    const near = { x0: Math.min(...xs) - 40, x1: Math.max(...xs) + 40, z0: Math.min(...zs) - 40, z1: Math.max(...zs) + 40 }
    const boxes = this.boxes
      .map((b) => (m.moved.has(b.id) ? { x0: b.box.x0 + dx, x1: b.box.x1 + dx, z0: b.box.z0 + dz, z1: b.box.z1 + dz } : b.box))
      .filter((b) => b.x0 < near.x1 && b.x1 > near.x0 && b.z0 < near.z1 && b.z1 > near.z0)
    const cables = m.live.flatMap((l, i) => (l.hose ? [] : [i]))
    const hoses = m.live.flatMap((l, i) => (l.hose ? [i] : []))
    const paths = new Map<number, Point[]>()
    route(cables.map((i) => legs[i]), boxes, [], 1.2).forEach((p, k) => paths.set(cables[k], p))
    route(hoses.map((i) => legs[i]), boxes, [], 3.2).forEach((p, k) => paths.set(hoses[k], p))
    m.live.forEach((l, i) => {
      const pts = paths.get(i)!.map((p) => V(p.x, 0, p.z))
      const curve = this.ortho(pts, l.hose ? 1.25 : l.r, l.hose ? 4 : 2.2)
      const n = Math.max(8, Math.ceil(curve.getLength() / 1.5))
      l.mesh.geometry.dispose()
      l.mesh.geometry = new THREE.TubeGeometry(curve, n, l.r, l.hose ? 14 : 8, false)
      if (l.inner) {
        l.inner.geometry.dispose()
        l.inner.geometry = new THREE.TubeGeometry(curve, n, l.r * 0.96, 14, false)
      }
    })
  }

  private onShiftUp = () => {
    const m = this.shift
    this.endShift()
    if (!m?.on) return
    this.dragged = true
    setTimeout(() => (this.dragged = false), 0)
    // Where it may not stand, it goes back where it was, and its cables too.
    if (!m.to) {
      m.objs.forEach((o, i) => o.position.copy(m.from[i]))
      this.dropLive(m)
      return
    }
    // Let go, what was drawn of its cables stays till the map is drawn again.
    for (const l of m.live) for (const x of [l.mesh, l.inner]) if (x) this.keep(x.geometry)
    // Where it stands is its middle moved as much as its box: an environment
    // by the middle of its plot, any other piece by where it stands.
    const cx = (m.box.x0 + m.box.x1) / 2
    const cz = (m.box.z0 + m.box.z1) / 2
    const t = this.things.get(m.id)
    const from = m.id.startsWith('env:') || !t ? new THREE.Vector2(cx, cz) : new THREE.Vector2(m.from[0].x, m.from[0].z)
    const places: MapPlace[] = [{ item: m.id, x: Math.round(from.x + m.to.x - cx), z: Math.round(from.y + m.to.y - cz) }]
    // Nothing else moves: every piece the map placed itself is held where it
    // stands, so that the map does not place it again around this one. Who
    // works in an environment goes with its plot.
    for (const p of this.plotBoxes)
      if (p.id !== m.id && !this.held.has(p.id)) places.push({ item: p.id, x: (p.box.x0 + p.box.x1) / 2, z: (p.box.z0 + p.box.z1) / 2 })
    for (const o of this.things.values())
      if (o.id !== m.id && o.kind !== 'env' && !this.homeOf.has(o.id) && !this.held.has(o.id)) places.push({ item: o.id, x: o.pos.x, z: o.pos.z })
    this.placer?.(places)
  }

  // redden tints a piece being moved red while it is over another, where it
  // may not stand, and gives it back its colours when it is not.
  private redden(m: NonNullable<typeof this.shift>, on: boolean) {
    if (on === m.red.size > 0) return
    if (!on) {
      for (const [mesh, was] of m.red) {
        for (const x of [mesh.material].flat()) x.dispose()
        mesh.material = was
      }
      m.red.clear()
      return
    }
    const red = new THREE.Color(tijolo)
    const tint = (x: THREE.Material) => {
      const c = x.clone() as THREE.Material & { color?: THREE.Color; emissive?: THREE.Color }
      c.color?.lerp(red, 0.7)
      c.emissive?.copy(red).multiplyScalar(0.35)
      return c
    }
    for (const o of m.objs)
      o.traverse((x) => {
        const mesh = x as THREE.Mesh
        if (!mesh.isMesh || m.red.has(mesh)) return
        m.red.set(mesh, mesh.material)
        mesh.material = Array.isArray(mesh.material) ? mesh.material.map(tint) : tint(mesh.material)
      })
  }

  // dropLive takes away what was drawn of a piece's cables while it moved,
  // and shows the real ones again.
  private dropLive(m: NonNullable<typeof this.shift>) {
    for (const l of m.live)
      for (const x of [l.mesh, l.inner]) {
        if (!x) continue
        x.removeFromParent()
        x.geometry.dispose()
      }
    for (const k of m.hidden.ropes) this.ropes?.off(k, false)
    for (const x of m.hidden.meshes) x.visible = true
  }

  private endShift() {
    window.removeEventListener('pointermove', this.onShiftMove)
    window.removeEventListener('pointerup', this.onShiftUp)
    if (this.shift) this.redden(this.shift, false)
    const g = this.shift?.ghost
    if (g) {
      g.removeFromParent()
      g.geometry.dispose()
      ;(g.material as THREE.Material).dispose()
    }
    this.shift = null
    this.controls.enabled = true
    this.canvas.style.cursor = ''
  }

  private flyTo(target: THREE.Vector3, dist: number) {
    const dir = this.camera.position.clone().sub(this.controls.target).normalize()
    this.fly = { t0: this.now, d: 1.1, fromT: this.controls.target.clone(), toT: target.clone(), fromP: this.camera.position.clone(), toP: target.clone().add(dir.multiplyScalar(dist)) }
  }

  // ---------- motion

  private resize() {
    const w = Math.max(1, this.stage.clientWidth)
    const h = Math.max(1, this.stage.clientHeight)
    this.renderer.setSize(w, h, false)
    this.labels.setSize(w, h)
    this.camera.aspect = w / h
    this.camera.updateProjectionMatrix()
    this.dirty = true
  }

  // gauge lowers the pixels a frame has, a quarter at a time down to one per
  // point, while the frames of a moving map come slower than 35 a second.
  private gauge(dt: number) {
    this.pace += (dt - this.pace) * 0.1
    this.slow = this.pace > 1 / 35 ? this.slow + 1 : 0
    if (this.slow < 90 || this.ratio <= 1) return
    this.ratio = Math.max(1, this.ratio - 0.25)
    this.renderer.setPixelRatio(this.ratio)
    this.resize()
    this.slow = 0
    this.pace = 1 / 60
  }

  private loop = (ms: number) => {
    if (this.stopped) return
    this.raf = requestAnimationFrame(this.loop)
    if (!document.hidden) this.tick(ms / 1000)
  }

  // level eases what is on toward 1, and what is off toward 0.
  private level(key: string, on: boolean, dt: number) {
    const was = this.levels.get(key) ?? 0
    const now = was + ((on ? 1 : 0) - was) * Math.min(1, dt * 3)
    this.levels.set(key, now)
    return now
  }

  private tick(t: number) {
    const dt = this.last === null ? 0 : Math.min(0.1, Math.max(0, t - this.last))
    this.last = t
    this.now = t
    if (!this.warm) return
    // While the canvas around it moves, the map rests: that motion comes first.
    if (!this.shift && !this.drag && window.frameElement?.closest('[data-gliding]')) return
    const live = this.live
    // Whether anything moves this frame, and whether what casts a shadow
    // does: the cables, a piece being moved, or an agent at work.
    let moving = false
    let shading = false
    let working = false
    // What a light waits for: "run:<agent>", "think:<motor>",
    // "drive:<browser>:<agent>" or "busy:<environment>:<agent>".
    const on = (key: string) => {
      const at = key.indexOf(':')
      const kind = key.slice(0, at)
      const what = key.slice(at + 1)
      if (kind === 'run') return live.running.includes(what)
      if (kind === 'think') return live.thinking.includes(what)
      if (kind === 'drive') return live.driving.includes(what)
      if (kind === 'busy') return live.busy.includes(what)
      return false
    }
    const levels = new Map<string, number>()
    const levelOf = (key: string) => {
      let l = levels.get(key)
      if (l === undefined) {
        const lit = on(key)
        l = this.level(key, lit, dt)
        levels.set(key, l)
        if (lit || l > 0.002) working = true
      }
      return l
    }

    const falling = !!this.ropes?.tick()
    if (falling) this.redrawHoses()
    for (const f of this.flows) {
      const l = levelOf(f.on)
      f.u += (dt * (4 + 16 * l)) / f.len
      const u = ((f.u % 1) + 1) % 1
      const chosen = !!this.sel && f.ids.includes(this.sel)
      f.mesh.visible = l > 0.03 && (chosen || (!this.sel && !f.soft))
      if (f.mesh.visible) {
        f.mesh.position.copy(f.curve.getPointAt(f.back ? 1 - u : u))
        f.mesh.scale.setScalar(l)
      }
    }
    for (const [slug, die] of this.dies) {
      const l = levelOf('think:' + slug)
      die.mat.emissiveIntensity = 0.25 + 1.4 * l
      die.glow.material.opacity = 0.25 + 0.6 * l
    }
    for (const [slug, ring] of this.rings) {
      const flash = Math.max(0, (this.flashes.get(slug) ?? -9) + 0.9 - t)
      if (flash > 0) moving = true
      ring.emissiveIntensity = 0.55 * levelOf('run:' + slug) + 0.9 * flash
    }
    const blink = Math.sin(t * 14) > 0
    for (const [slug, leds] of this.leds) {
      const busy = live.busy.some((b) => b.startsWith(slug + ':'))
      if (busy) moving = true
      for (const led of leds) led.visible = !busy || blink
    }
    for (let i = this.shots.length - 1; i >= 0; i--) {
      const s = this.shots[i]
      const k = (t - s.t0) / s.d
      if (k > 1) {
        s.mesh.removeFromParent()
        ;(s.mesh.children[0] as THREE.Sprite).material.dispose()
        this.shots.splice(i, 1)
        if (s.into) this.flashes.set(s.into, t)
        continue
      }
      s.mesh.visible = k >= 0
      if (k < 0) continue
      const u = ease(k)
      s.mesh.position.copy(s.path.getPointAt(u))
      s.mesh.quaternion.setFromUnitVectors(X, s.path.getTangentAt(u))
    }
    for (const m of this.motions) m(t, dt, levelOf)
    for (const m of this.markers) (m.material as THREE.MeshBasicMaterial).opacity = 0.55 + 0.35 * Math.sin(t * 5)
    if (this.fly) {
      const k = Math.min(1, (t - this.fly.t0) / this.fly.d)
      const e = ease(k)
      this.controls.target.lerpVectors(this.fly.fromT, this.fly.toT, e)
      this.camera.position.lerpVectors(this.fly.fromP, this.fly.toP, e)
      if (k >= 1) this.fly = null
    }
    // The middle of the view moves out from under a sheet.
    const n = this.insetNow
    for (const k of ['right', 'bottom', 'top'] as const) {
      const gap = this.inset[k] - n[k]
      if (Math.abs(gap) < 0.05) n[k] = this.inset[k]
      else {
        n[k] += gap * Math.min(1, dt * 6)
        moving = true
      }
    }
    const w = Math.max(1, this.stage.clientWidth)
    const h = Math.max(1, this.stage.clientHeight)
    if (n.right > 0.5 || n.bottom > 0.5 || n.top > 0.5) this.camera.setViewOffset(w, h, n.right / 2, (n.bottom - n.top) / 2, w, h)
    else if (this.camera.view?.enabled) this.camera.clearViewOffset()
    this.controls.update()
    // From far, the labels keep only their names.
    const far = h / (this.camera.position.distanceTo(this.controls.target) * 2 * Math.tan(THREE.MathUtils.degToRad(this.camera.fov / 2))) < 3.2
    if (far !== this.far) {
      this.far = far
      this.layer.toggleAttribute('data-far', far)
    }
    if (this.shots.length || this.markers.length || this.fly) moving = true
    shading = falling || !!this.shift || !!this.drag
    if (shading) moving = true
    // Alone, the small lights of an agent at work are drawn 30 times a second.
    if (working && !moving && !this.dirty) {
      if (t - this.drawn < 1 / 31) {
        this.streak = false // it isn't slow: it waits
        return
      }
      moving = true
    }
    // Still, it is drawn only when something changed; once a second anyway.
    if (!moving && !this.dirty && t - this.drawn < 1) {
      this.streak = false
      return
    }
    // An agent at work moves only small things: their shadows, ten times a
    // second.
    this.renderer.shadowMap.needsUpdate = this.shade || shading || (working && t - this.shaded > 0.1)
    if (this.renderer.shadowMap.needsUpdate) this.shaded = t
    // Frames drawn one after another tell how fast the map can go.
    // A long time between two is a rest, as out of sight, and not a slow map.
    if (this.streak && !falling && t - this.drawn < 0.5) this.gauge(t - this.drawn)
    this.streak = true
    this.dirty = this.shade = false
    this.drawn = t
    this.renderer.render(this.scene, this.camera)
    this.labels.render(this.scene, this.camera)
  }
}

// drawnByProcessor tells whether this browser draws 3D with no graphics card.
// It goes by the name of what draws, since a browser may be set not to say
// that it is slow, as Nexus's own are.
export function drawnByProcessor() {
  const gl = document.createElement('canvas').getContext('webgl2')
  if (!gl) return false
  const more = gl.getExtension('WEBGL_debug_renderer_info')
  const name = String(gl.getParameter(more ? more.UNMASKED_RENDERER_WEBGL : gl.RENDERER))
  gl.getExtension('WEBGL_lose_context')?.loseContext()
  return /swiftshader|llvmpipe|softpipe|software|basic render/i.test(name)
}
